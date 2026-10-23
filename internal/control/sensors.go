// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"context"
	"errors"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
)

// Selector picks temperature sensors by any combination of name, number,
// entity, and entity instance. The probe command lists these fields. Every
// field that is set must match.
type Selector struct {
	// Number is the sensor number.
	Number *uint8 `json:"number,omitempty" yaml:"number,omitempty"`

	// Entity is the entity ID such as 3 for a processor.
	Entity *uint8 `json:"entity,omitempty" yaml:"entity,omitempty"`

	// Instance is the entity instance.
	Instance *uint8 `json:"instance,omitempty" yaml:"instance,omitempty"`

	// Name is the sensor ID string.
	Name string `json:"name,omitempty" yaml:"name,omitempty"`
}

// Sensors selects the temperatures a policy reads.
type Sensors struct {
	// Inlet selects the inlet temperature. A zero selector reads none.
	Inlet Selector `json:"inlet" yaml:"inlet"`

	// Exhaust selects the exhaust temperature. A zero selector reads none.
	Exhaust Selector `json:"exhaust" yaml:"exhaust"`

	// CPUs select the processor temperatures. Each selector may match several
	// sensors.
	CPUs []Selector `json:"cpus" yaml:"cpus"` //nolint:tagliatelle // "cpus" is the plural of the initialism.
}

// Temperature is one temperature sensor's reading.
type Temperature struct {
	// Name is the sensor's ID string.
	Name string

	// Role is what the sensor measures for the policy.
	Role Role

	// Celsius is the reading in degrees Celsius.
	Celsius float64

	// Number is the sensor number. It tells apart sensors that share a name.
	// One example is an R730xd's two "Temp" processor sensors.
	Number uint8
}

// Role is what a temperature sensor measures for the policy.
type Role string

// Fan is one fan's speed.
type Fan struct {
	// Name is the fan sensor's ID string.
	Name string

	// RPM is the speed in revolutions per minute.
	RPM float64

	// Number is the sensor number. It tells apart sensors that share a name.
	Number uint8
}

// discovery is the set of sensors found in the SDR repository.
type discovery struct {
	// inlet is the inlet sensor, or nil.
	inlet *sdr.FullSensor

	// exhaust is the exhaust sensor, or nil.
	exhaust *sdr.FullSensor

	// cpus are the CPU sensors.
	cpus []sdr.FullSensor

	// fans are the fan speed sensors.
	fans []sdr.FullSensor

	// hasPower reports a BMC that answers the DCMI power reading.
	hasPower bool
}

// Temperature roles. They are metric label values. The set must stay fixed.
const (
	// RoleCPU is a processor temperature.
	RoleCPU Role = "cpu"

	// RoleInlet is the inlet air temperature.
	RoleInlet Role = "inlet"

	// RoleExhaust is the exhaust air temperature.
	RoleExhaust Role = "exhaust"
)

// Default sensor names of a 13th generation PowerEdge.
const (
	// defaultInlet is the inlet temperature sensor's name.
	defaultInlet = "Inlet Temp"

	// defaultExhaust is the exhaust temperature sensor's name.
	defaultExhaust = "Exhaust Temp"
)

// Sensor errors.
var (
	// ErrSelector reports a selector that cannot be used.
	ErrSelector = errors.New("control: invalid sensor selector")

	// ErrNoCPUSensor reports a repository with no sensor the CPU selectors
	// match.
	ErrNoCPUSensor = errors.New("control: no CPU temperature sensor found")
)

// DefaultSensors returns the selectors for a 13th generation PowerEdge: every
// processor temperature, "Inlet Temp", and "Exhaust Temp".
//
// Returns:
//   - Sensors: the selectors.
func DefaultSensors() Sensors {
	processor := uint8(sdr.EntityProcessor)

	return Sensors{
		CPUs:    []Selector{{Number: nil, Entity: &processor, Instance: nil, Name: ""}},
		Inlet:   Selector{Number: nil, Entity: nil, Instance: nil, Name: defaultInlet},
		Exhaust: Selector{Number: nil, Entity: nil, Instance: nil, Name: defaultExhaust},
	}
}

// IsZero reports a selector with no field set.
//
// Returns:
//   - bool: true when nothing is selected.
func (s Selector) IsZero() bool {
	return s.Number == nil && s.Entity == nil && s.Instance == nil && s.Name == ""
}

// Matches reports whether a sensor matches every field that is set.
//
// Parameters:
//   - sensor: the sensor's record.
//
// Returns:
//   - bool: true for a match. A zero selector matches nothing.
func (s Selector) Matches(sensor sdr.FullSensor) bool {
	return !s.IsZero() &&
		(s.Number == nil || *s.Number == sensor.Number) &&
		(s.Entity == nil || *s.Entity == uint8(sensor.Entity)) &&
		(s.Instance == nil || *s.Instance == sensor.EntityInstance) &&
		(s.Name == "" || s.Name == sensor.Name)
}

// Validate checks that at least one CPU selector exists and each selects
// something.
//
// Returns:
//   - error: [ErrSelector] describing the first problem.
func (s Sensors) Validate() error {
	if len(s.CPUs) == 0 {
		return fmt.Errorf("%w: no CPU selector", ErrSelector)
	}

	for i, selector := range s.CPUs {
		if selector.IsZero() {
			return fmt.Errorf("%w: CPU selector %d sets no field", ErrSelector, i)
		}
	}

	return nil
}

// discover finds the selected sensors, the fans, and DCMI power support.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session.
//   - selectors: the sensor selectors.
//
// Returns:
//   - *discovery: the sensors found.
//   - error: a repository read failure, or [ErrNoCPUSensor].
func discover(ctx context.Context, sender ipmi.Sender, selectors Sensors) (*discovery, error) {
	records, err := sdr.ReadRepository(ctx, sender)
	if err != nil {
		return nil, fmt.Errorf("read SDR repository: %w", err)
	}

	sensors, err := sdr.FullSensors(records)
	if err != nil {
		return nil, fmt.Errorf("parse SDR repository: %w", err)
	}

	found := &discovery{inlet: nil, exhaust: nil, cpus: nil, fans: nil, hasPower: false}

	for i := range sensors {
		found.add(&sensors[i], selectors)
	}

	if len(found.cpus) == 0 {
		return nil, ErrNoCPUSensor
	}

	_, err = dcmi.GetPowerReading(ctx, sender)
	found.hasPower = err == nil

	return found, nil
}

// add files one sensor under the role its selectors give it.
//
// Parameters:
//   - sensor: the sensor's record.
//   - selectors: the sensor selectors.
func (d *discovery) add(sensor *sdr.FullSensor, selectors Sensors) {
	switch {
	case sensor.Type == sdr.SensorFan && sensor.Unit == sdr.UnitRPM:
		d.fans = append(d.fans, *sensor)
	case sensor.Type != sdr.SensorTemperature:
	case d.inlet == nil && selectors.Inlet.Matches(*sensor):
		d.inlet = sensor
	case d.exhaust == nil && selectors.Exhaust.Matches(*sensor):
		d.exhaust = sensor
	case matchesAny(selectors.CPUs, *sensor):
		d.cpus = append(d.cpus, *sensor)
	default:
	}
}

// read reads the selected temperatures, the fans, and the power into a sample.
// The sample is left unchanged on failure.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session.
//   - sample: the sample to fill. A temperature whose reading is unavailable
//     is left out.
//
// Returns:
//   - error: a failure to read a temperature.
func (d *discovery) read(ctx context.Context, sender ipmi.Sender, sample *Sample) error {
	var (
		readings     Readings
		temperatures []Temperature
	)

	for _, cpu := range d.cpus {
		value, ok, err := readValue(ctx, sender, cpu)
		if err != nil {
			return err
		}

		if ok {
			readings.CPUs = append(readings.CPUs, value)
			temperatures = append(temperatures,
				Temperature{Name: cpu.Name, Role: RoleCPU, Celsius: value, Number: cpu.Number})
		}
	}

	for _, optional := range []struct {
		sensor *sdr.FullSensor
		value  *float64
		valid  *bool
		role   Role
	}{
		{sensor: d.inlet, value: &readings.Inlet, valid: &readings.HasInlet, role: RoleInlet},
		{sensor: d.exhaust, value: &readings.Exhaust, valid: &readings.HasExhaust, role: RoleExhaust},
	} {
		if optional.sensor == nil {
			continue
		}

		value, ok, err := readValue(ctx, sender, *optional.sensor)
		if err != nil {
			return err
		}

		if ok {
			*optional.value, *optional.valid = value, true
			temperatures = append(temperatures,
				Temperature{
					Name: optional.sensor.Name, Role: optional.role, Celsius: value, Number: optional.sensor.Number,
				})
		}
	}

	sample.Readings, sample.Temperatures = readings, temperatures
	sample.Fans, sample.Power = d.readFans(ctx, sender), d.readPower(ctx, sender)

	return nil
}

// readFans reads every fan. It skips any that fails.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session.
//
// Returns:
//   - []Fan: the fans that read.
func (d *discovery) readFans(ctx context.Context, sender ipmi.Sender) []Fan {
	fans := make([]Fan, 0, len(d.fans))

	for _, fan := range d.fans {
		rpm, ok, err := readValue(ctx, sender, fan)
		if err == nil && ok {
			fans = append(fans, Fan{Name: fan.Name, RPM: rpm, Number: fan.Number})
		}
	}

	return fans
}

// readPower reads the DCMI power reading when the BMC supports it.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session.
//
// Returns:
//   - *dcmi.PowerReading: the reading, or nil when unsupported, inactive, or
//     failed.
func (d *discovery) readPower(ctx context.Context, sender ipmi.Sender) *dcmi.PowerReading {
	if !d.hasPower {
		return nil
	}

	power, err := dcmi.GetPowerReading(ctx, sender)
	if err != nil || !power.Active {
		return nil
	}

	return &power
}

// readValue reads one sensor and converts its reading.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session.
//   - sensor: the sensor.
//
// Returns:
//   - float64: the value.
//   - bool: true for a valid, convertible reading.
//   - error: a failure to read.
func readValue(ctx context.Context, sender ipmi.Sender, sensor sdr.FullSensor) (float64, bool, error) {
	reading, err := sdr.GetSensorReading(ctx, sender, sensor.Number)
	if err != nil {
		return 0, false, fmt.Errorf("read %s: %w", sensor.Name, err)
	}

	value, ok := sensor.Value(reading)

	return value, ok, nil
}

// matchesAny reports whether any selector matches a sensor.
//
// Parameters:
//   - selectors: the selectors.
//   - sensor: the sensor's record.
//
// Returns:
//   - bool: true for a match.
func matchesAny(selectors []Selector, sensor sdr.FullSensor) bool {
	for _, selector := range selectors {
		if selector.Matches(sensor) {
			return true
		}
	}

	return false
}
