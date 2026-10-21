// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/cmd/options"
	"github.com/nicholas-fedor/gpsu/internal/cmd/probe"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
)

// bmcProber implements [probe.Prober] over a lanplus session.
type bmcProber struct{}

var _ probe.Prober = bmcProber{}

// Probe opens a session, reads the Device ID, the sensors, and the DCMI power
// reading, and closes the session.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - bmc: the BMC to probe.
//
// Returns:
//   - probe.Report: what the BMC reported.
//   - error: a login, exchange, or close failure.
func (bmcProber) Probe(ctx context.Context, bmc options.BMC) (probe.Report, error) {
	session, err := lanplus.Open(ctx, lanplusConfig(bmc))
	if err != nil {
		return probe.Report{}, fmt.Errorf("open session: %w", err)
	}

	report, err := describe(ctx, session)

	report.Address = bmc.Address
	report.CipherSuite = session.Suite().ID
	report.Privilege = session.Privilege()

	closeErr := session.Close(context.WithoutCancel(ctx))
	if closeErr != nil {
		closeErr = fmt.Errorf("close session: %w", closeErr)
	}

	if err != nil {
		return probe.Report{}, errors.Join(err, closeErr)
	}

	return report, closeErr
}

// describe reads everything a probe reports.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the open session.
//
// Returns:
//   - probe.Report: the device, sensors, and power reading.
//   - error: a read failure. A BMC without DCMI is not a failure.
func describe(ctx context.Context, sender ipmi.Sender) (probe.Report, error) {
	device, err := ipmi.GetDeviceID(ctx, sender)
	if err != nil {
		return probe.Report{}, fmt.Errorf("read device ID: %w", err)
	}

	sensors, err := readSensors(ctx, sender)
	if err != nil {
		return probe.Report{}, err
	}

	power, err := readPower(ctx, sender)
	if err != nil {
		return probe.Report{}, err
	}

	return probe.Report{
		Power: power, Address: "", Sensors: sensors, Device: device, CipherSuite: 0, Privilege: 0,
	}, nil
}

// readPower reads the DCMI power reading, if the BMC has DCMI.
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
//   - []probe.SensorReport: the sensors in repository order.
//   - error: a repository read failure. A sensor that cannot be read is
//     reported as unavailable instead.
func readSensors(ctx context.Context, sender ipmi.Sender) ([]probe.SensorReport, error) {
	records, err := sdr.ReadRepository(ctx, sender)
	if err != nil {
		return nil, fmt.Errorf("read SDR repository: %w", err)
	}

	sensors, err := sdr.FullSensors(records)
	if err != nil {
		return nil, fmt.Errorf("parse SDR repository: %w", err)
	}

	reports := make([]probe.SensorReport, 0, len(sensors))

	for _, sensor := range sensors {
		if sensor.Factors.Format == sdr.FormatNone {
			continue
		}

		report := probe.SensorReport{
			Name: sensor.Name, Value: 0, Number: sensor.Number, Entity: sensor.Entity,
			Instance: sensor.EntityInstance, Unit: sensor.Unit, Valid: false,
		}

		reading, readErr := sdr.GetSensorReading(ctx, sender, sensor.Number)
		if readErr == nil {
			report.Value, report.Valid = sensor.Value(reading)
		}

		reports = append(reports, report)
	}

	return reports, nil
}

// lanplusConfig converts resolved BMC settings to a session configuration.
//
// Parameters:
//   - bmc: the resolved settings.
//
// Returns:
//   - lanplus.Config: the session configuration.
func lanplusConfig(bmc options.BMC) lanplus.Config {
	return lanplus.Config{
		Address:      bmc.Address,
		Username:     bmc.Username,
		Password:     bmc.Password,
		BMCKey:       "",
		CipherSuites: bmc.CipherSuites,
		Timeout:      bmc.Timeout,
		Retries:      0,
		Privilege:    ipmi.PrivilegeAdministrator,
	}
}
