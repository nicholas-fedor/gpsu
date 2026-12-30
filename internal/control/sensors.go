// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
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

// Miss is a selected temperature whose first read in a tick gave no value.
// The tick reads it once more before it counts as missing.
type Miss struct {
	// Name is the sensor's ID string.
	Name string

	// Number is the sensor number.
	Number uint8

	// Scanning reports that the BMC was scanning the sensor at the first read.
	Scanning bool

	// Unavailable reports that the BMC flagged the first reading unavailable.
	Unavailable bool

	// Recovered reports that the second read gave a value.
	Recovered bool
}

// temperatureSlot is one selected temperature sensor and its role.
type temperatureSlot struct {
	// role is what the sensor measures.
	role Role

	// sensor is the sensor's record.
	sensor sdr.FullSensor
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

// retryDelay is how long a tick waits before it reads again the temperatures
// that gave no value. An iDRAC now and then flags its CPU readings
// unavailable for a moment. A second read half a second later finds them
// again.
const retryDelay = 500 * time.Millisecond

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

// Roles returns the role the selectors give each sensor. Only temperature
// sensors get one. The first sensor the inlet selector matches is the inlet.
// The same holds for the exhaust. Every other temperature a CPU selector
// matches is a CPU.
//
// Parameters:
//   - sensors: the sensors' records in repository order.
//
// Returns:
//   - []Role: each sensor's role in the same order, or "" for none.
func (s Sensors) Roles(sensors []sdr.FullSensor) []Role {
	roles := make([]Role, 0, len(sensors))
	inlet, exhaust := false, false

	for i := range sensors {
		sensor := &sensors[i]

		var role Role

		switch {
		case sensor.Type != sdr.SensorTemperature:
		case !inlet && s.Inlet.Matches(*sensor):
			role, inlet = RoleInlet, true
		case !exhaust && s.Exhaust.Matches(*sensor):
			role, exhaust = RoleExhaust, true
		case matchesAny(s.CPUs, *sensor):
			role = RoleCPU
		default:
		}

		roles = append(roles, role)
	}

	return roles
}

// Validate checks that at least one CPU selector exists and each selects
// something.
//
// Returns:
//   - error: [ErrSelector] describing the first problem.
func (s Sensors) Validate() error {
	if len(s.CPUs) == 0 {
		return refusal.Newf(ErrSelector, "pick at least one CPU sensor")
	}

	for i, selector := range s.CPUs {
		if selector.IsZero() {
			return refusal.Newf(ErrSelector, "CPU sensor %d needs a number, an entity, an instance, or a name", i+1)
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
//   - error: a repository read failure, [ErrNoCPUSensor], or ctx's end.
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

	roles := selectors.Roles(sensors)
	for i := range sensors {
		found.add(&sensors[i], roles[i])
	}

	if len(found.cpus) == 0 {
		return nil, ErrNoCPUSensor
	}

	_, err = dcmi.GetPowerReading(ctx, sender)
	if ctx.Err() != nil {
		return nil, fmt.Errorf("check for power readings: %w", ctx.Err())
	}

	// A request can time out at ctx's deadline just before ctx itself ends.
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return nil, fmt.Errorf("check for power readings: %w", err)
	}

	found.hasPower = err == nil

	return found, nil
}

// add files one sensor under its role. A fan speed sensor needs no role.
//
// Parameters:
//   - sensor: the sensor's record.
//   - role: the role its selectors give it, or "" for none.
func (d *discovery) add(sensor *sdr.FullSensor, role Role) {
	switch {
	case sensor.Type == sdr.SensorFan && sensor.Unit == sdr.UnitRPM:
		d.fans = append(d.fans, *sensor)
	case role == RoleInlet:
		d.inlet = sensor
	case role == RoleExhaust:
		d.exhaust = sensor
	case role == RoleCPU:
		d.cpus = append(d.cpus, *sensor)
	default:
	}
}

// read reads the selected temperatures, the fans, and the power into a sample.
// A temperature that gives no value is read once more after [retryDelay]. A
// temperature still without a value is left out. The sample is left
// unchanged on failure.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session.
//   - sample: the sample to fill. Its misses list each temperature whose first
//     read gave no value.
//
// Returns:
//   - error: a failure to read a temperature, or ctx's end while waiting to
//     read one again.
func (d *discovery) read(ctx context.Context, sender ipmi.Sender, sample *Sample) error {
	slots := d.temperatureSlots()
	values := make([]float64, 0, len(slots))
	valid := make([]bool, 0, len(slots))

	var misses []Miss

	for _, slot := range slots {
		reading, err := sdr.GetSensorReading(ctx, sender, slot.sensor.Number)
		if err != nil {
			return fmt.Errorf("read %s: %w", slot.sensor.Name, err)
		}

		value, ok := slot.sensor.Value(reading)

		values, valid = append(values, value), append(valid, ok)

		if !ok {
			misses = append(misses, Miss{
				Name: slot.sensor.Name, Number: slot.sensor.Number, Scanning: reading.ScanningEnabled,
				Unavailable: reading.Unavailable, Recovered: false,
			})
		}
	}

	err := readAgain(ctx, sender, slots, values, valid, misses)
	if err != nil {
		return err
	}

	sample.Readings, sample.Temperatures = readingsOf(slots, values, valid)
	sample.Misses = misses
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

// temperatureSlots lists the selected temperature sensors: the CPUs, then the
// inlet and the exhaust when they were found.
//
// Returns:
//   - []temperatureSlot: the sensors with their roles.
func (d *discovery) temperatureSlots() []temperatureSlot {
	slots := make([]temperatureSlot, 0, len(d.cpus)+2) //nolint:mnd // The inlet and the exhaust.

	for _, cpu := range d.cpus {
		slots = append(slots, temperatureSlot{role: RoleCPU, sensor: cpu})
	}

	if d.inlet != nil {
		slots = append(slots, temperatureSlot{role: RoleInlet, sensor: *d.inlet})
	}

	if d.exhaust != nil {
		slots = append(slots, temperatureSlot{role: RoleExhaust, sensor: *d.exhaust})
	}

	return slots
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

// readAgain waits [retryDelay] once, then reads again each temperature that
// missed. It marks the misses whose second read gave a value.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session.
//   - slots: the selected temperature sensors.
//   - values: each sensor's value. Recovered values are filled in.
//   - valid: whether each value is set. Recovered values are marked.
//   - misses: the temperatures that missed. Recovered ones are marked.
//
// Returns:
//   - error: a failure to read, or ctx's end while waiting.
func readAgain(
	ctx context.Context, sender ipmi.Sender, slots []temperatureSlot, values []float64, valid []bool, misses []Miss,
) error {
	if len(misses) == 0 {
		return nil
	}

	timer := time.NewTimer(retryDelay)
	defer timer.Stop()

	select {
	case <-timer.C:
	case <-ctx.Done():
		return fmt.Errorf("wait to read the temperatures again: %w", ctx.Err())
	}

	for i := range misses {
		missed := func(slot temperatureSlot) bool { return slot.sensor.Number == misses[i].Number }
		index := slices.IndexFunc(slots, missed)

		value, ok, err := readValue(ctx, sender, slots[index].sensor)
		if err != nil {
			return err
		}

		values[index], valid[index], misses[i].Recovered = value, ok, ok
	}

	return nil
}

// readingsOf turns the read values into the policy's readings and the
// sample's temperatures. A value that never read is left out.
//
// Parameters:
//   - slots: the selected temperature sensors.
//   - values: each sensor's value.
//   - valid: whether each value is set.
//
// Returns:
//   - Readings: the policy's readings.
//   - []Temperature: the temperatures that read.
func readingsOf(slots []temperatureSlot, values []float64, valid []bool) (Readings, []Temperature) {
	var (
		readings     Readings
		temperatures []Temperature
	)

	for i, slot := range slots {
		if !valid[i] {
			continue
		}

		switch slot.role {
		case RoleCPU:
			readings.CPUs = append(readings.CPUs, values[i])
		case RoleInlet:
			readings.Inlet, readings.HasInlet = values[i], true
		case RoleExhaust:
			readings.Exhaust, readings.HasExhaust = values[i], true
		default:
		}

		temperatures = append(temperatures, Temperature{
			Name: slot.sensor.Name, Role: slot.role, Celsius: values[i], Number: slot.sensor.Number,
		})
	}

	return readings, temperatures
}
