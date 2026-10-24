// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package probe

import (
	"context"
	"errors"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/dell"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
)

// Report is what a probe found.
type Report struct {
	// Power is the DCMI power reading, or nil when the BMC has no DCMI.
	Power *dcmi.PowerReading

	// PCIeCooling reports whether the iDRAC's cooling response to
	// third-party PCIe cards is on. It is nil when the BMC refuses Dell's
	// command.
	PCIeCooling *bool

	// Address is the BMC that was probed.
	Address string

	// Sensors are the BMC's analog sensors and their readings.
	Sensors []Sensor

	// Device is the BMC's Get Device ID response.
	Device ipmi.DeviceID

	// CipherSuite is the negotiated cipher suite ID.
	CipherSuite uint8

	// Privilege is the session's privilege level.
	Privilege ipmi.Privilege
}

// Sensor is one analog sensor and its reading.
type Sensor struct {
	// Name is the sensor ID string.
	Name string

	// Value is the reading in Unit. It is valid when Valid is true.
	Value float64

	// Number is the sensor number.
	Number uint8

	// Entity is the monitored entity.
	Entity sdr.EntityID

	// Instance is the entity instance.
	Instance uint8

	// Unit is the reading's unit.
	Unit sdr.Unit

	// Type is what the sensor measures.
	Type sdr.SensorType

	// Valid reports a reading that is available and converts.
	Valid bool
}

// Prober logs in to a BMC and describes it. [Service] implements it. The
// probe command takes it. That way the command can be tested with a fake.
type Prober interface {
	// Probe opens a session and reads what the BMC reports. It then closes the
	// session.
	//
	// Parameters:
	//   - ctx: cancellation and deadline.
	//   - cfg: the BMC to probe and how to log in.
	//
	// Returns:
	//   - Report: what the BMC reported.
	//   - error: a login or read failure.
	Probe(ctx context.Context, cfg lanplus.Config) (Report, error)
}

// Service probes BMCs over lanplus sessions.
type Service struct{}

var _ Prober = Service{}

// New returns a probe service.
//
// Returns:
//   - Service: the service.
func New() Service {
	return Service{}
}

// Probe opens a session and reads the Device ID, the sensors, and the DCMI
// power reading. It then closes the session.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - cfg: the BMC to probe and how to log in.
//
// Returns:
//   - Report: what the BMC reported.
//   - error: a login, read, or close failure.
func (Service) Probe(ctx context.Context, cfg lanplus.Config) (Report, error) {
	session, err := lanplus.Open(ctx, cfg)
	if err != nil {
		return Report{}, fmt.Errorf("open session: %w", err)
	}

	report, err := Describe(ctx, session)

	report.Address = cfg.Address
	report.CipherSuite = session.Suite().ID
	report.Privilege = session.Privilege()

	closeErr := session.Close(context.WithoutCancel(ctx))
	if closeErr != nil {
		closeErr = fmt.Errorf("close session: %w", closeErr)
	}

	if err != nil {
		return Report{}, errors.Join(err, closeErr)
	}

	return report, closeErr
}

// Describe reads the device, sensors, and power reading over a session that
// is already open. The report leaves the address and session fields unset.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session.
//
// Returns:
//   - Report: the device, sensors, and power reading.
//   - error: a read failure. A BMC without DCMI is not a failure.
func Describe(ctx context.Context, sender ipmi.Sender) (Report, error) {
	device, err := ipmi.GetDeviceID(ctx, sender)
	if err != nil {
		return Report{}, fmt.Errorf("read device ID: %w", err)
	}

	sensors, err := readSensors(ctx, sender)
	if err != nil {
		return Report{}, err
	}

	power, err := readPower(ctx, sender)
	if err != nil {
		return Report{}, err
	}

	cooling, err := readPCIeCooling(ctx, sender)
	if err != nil {
		return Report{}, err
	}

	return Report{
		Power: power, PCIeCooling: cooling, Address: "", Sensors: sensors, Device: device, CipherSuite: 0,
		Privilege: 0,
	}, nil
}

// readPCIeCooling reads the iDRAC's cooling response to third-party PCIe
// cards if the BMC has Dell's command.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the open session.
//
// Returns:
//   - *bool: true when the response is on, or nil when the BMC refuses the
//     command.
//   - error: a transport failure.
func readPCIeCooling(ctx context.Context, sender ipmi.Sender) (*bool, error) {
	enabled, err := dell.PCIeCooling(ctx, sender)

	switch {
	case err == nil:
		return &enabled, nil
	case errors.Is(err, ipmi.ErrCompletionCode), errors.Is(err, dell.ErrMalformedResponse):
		return nil, nil //nolint:nilnil // A BMC without Dell's command simply has no setting to show.
	default:
		return nil, fmt.Errorf("read PCIe cooling response: %w", err)
	}
}

// readPower reads the DCMI power reading if the BMC has DCMI.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the open session.
//
// Returns:
//   - *dcmi.PowerReading: the reading, or nil when the BMC refuses the
//     command.
//   - error: a transport failure.
func readPower(ctx context.Context, sender ipmi.Sender) (*dcmi.PowerReading, error) {
	power, err := dcmi.GetPowerReading(ctx, sender)

	switch {
	case err == nil:
		return &power, nil
	case errors.Is(err, ipmi.ErrCompletionCode):
		return nil, nil //nolint:nilnil // A BMC without DCMI simply has no power reading.
	default:
		return nil, fmt.Errorf("read power: %w", err)
	}
}

// readSensors reads the SDR repository and every analog sensor it describes.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the open session.
//
// Returns:
//   - []Sensor: the sensors in repository order.
//   - error: a repository read failure. A sensor that cannot be read is
//     reported as unavailable instead.
func readSensors(ctx context.Context, sender ipmi.Sender) ([]Sensor, error) {
	records, err := sdr.ReadRepository(ctx, sender)
	if err != nil {
		return nil, fmt.Errorf("read SDR repository: %w", err)
	}

	full, err := sdr.FullSensors(records)
	if err != nil {
		return nil, fmt.Errorf("parse SDR repository: %w", err)
	}

	sensors := make([]Sensor, 0, len(full))

	for _, record := range full {
		if record.Factors.Format == sdr.FormatNone {
			continue
		}

		sensor := Sensor{
			Name: record.Name, Value: 0, Number: record.Number, Entity: record.Entity,
			Instance: record.EntityInstance, Unit: record.Unit, Type: record.Type, Valid: false,
		}

		reading, readErr := sdr.GetSensorReading(ctx, sender, record.Number)
		if readErr == nil {
			sensor.Value, sensor.Valid = record.Value(reading)
		}

		sensors = append(sensors, sensor)
	}

	return sensors, nil
}
