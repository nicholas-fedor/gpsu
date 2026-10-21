// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package sdr

import "fmt"

// Unit is a sensor unit type code. IPMI v2.0 rev 1.1 §43.17, Table 43-15.
type Unit uint8

// EntityID identifies the physical entity a sensor monitors. IPMI v2.0 rev 1.1
// §43.14, Table 43-13.
type EntityID uint8

// SensorType is a sensor type code. IPMI v2.0 rev 1.1 §42.2, Table 42-3.
type SensorType uint8

// AnalogFormat is how a raw analog reading is encoded. IPMI v2.0 rev 1.1
// Table 43-1, Sensor Units 1, bits [7:6].
type AnalogFormat uint8

// Linearization is the function applied after the linear conversion. IPMI
// v2.0 rev 1.1 Table 43-1, byte 24.
type Linearization uint8

// Unit type codes gpsu reads. IPMI v2.0 rev 1.1 Table 43-15.
const (
	// UnitUnspecified is an unspecified unit.
	UnitUnspecified Unit = 0

	// UnitCelsius is degrees Celsius.
	UnitCelsius Unit = 1

	// UnitFahrenheit is degrees Fahrenheit.
	UnitFahrenheit Unit = 2

	// UnitKelvin is degrees Kelvin.
	UnitKelvin Unit = 3

	// UnitVolts is volts.
	UnitVolts Unit = 4

	// UnitAmps is amperes.
	UnitAmps Unit = 5

	// UnitWatts is watts.
	UnitWatts Unit = 6

	// UnitRPM is revolutions per minute.
	UnitRPM Unit = 18
)

// Entity IDs of the sensors gpsu reads. IPMI v2.0 rev 1.1 Table 43-13.
const (
	// EntityProcessor is a processor.
	EntityProcessor EntityID = 0x03

	// EntitySystemBoard is the main system board. Dell's inlet and exhaust
	// temperatures sit on it.
	EntitySystemBoard EntityID = 0x07

	// EntityPowerSupply is a power supply.
	EntityPowerSupply EntityID = 0x0A

	// EntitySystemChassis is the system chassis.
	EntitySystemChassis EntityID = 0x17

	// EntityFan is a fan or cooling device.
	EntityFan EntityID = 0x1D
)

// Sensor type codes of the sensors gpsu reads. IPMI v2.0 rev 1.1 Table 42-3.
const (
	// SensorTemperature is a temperature sensor.
	SensorTemperature SensorType = 0x01

	// SensorVoltage is a voltage sensor.
	SensorVoltage SensorType = 0x02

	// SensorCurrent is a current sensor. Dell's power consumption sensor uses
	// it with watts as its unit.
	SensorCurrent SensorType = 0x03

	// SensorFan is a fan sensor.
	SensorFan SensorType = 0x04
)

// Analog data formats. IPMI v2.0 rev 1.1 Table 43-1, byte 21, bits [7:6].
const (
	// FormatUnsigned is an unsigned raw reading.
	FormatUnsigned AnalogFormat = 0

	// FormatOnesComplement is a signed 1's complement raw reading.
	FormatOnesComplement AnalogFormat = 1

	// FormatTwosComplement is a signed 2's complement raw reading.
	FormatTwosComplement AnalogFormat = 2

	// FormatNone means the sensor returns no analog reading.
	FormatNone AnalogFormat = 3
)

// Linearization functions. IPMI v2.0 rev 1.1 Table 43-1, byte 24.
const (
	// Linear applies no function.
	Linear Linearization = 0x00

	// LinearLn is the natural logarithm.
	LinearLn Linearization = 0x01

	// LinearLog10 is the base 10 logarithm.
	LinearLog10 Linearization = 0x02

	// LinearLog2 is the base 2 logarithm.
	LinearLog2 Linearization = 0x03

	// LinearExp is e to the power.
	LinearExp Linearization = 0x04

	// LinearExp10 is 10 to the power.
	LinearExp10 Linearization = 0x05

	// LinearExp2 is 2 to the power.
	LinearExp2 Linearization = 0x06

	// LinearInverse is 1/x.
	LinearInverse Linearization = 0x07

	// LinearSquare is x squared.
	LinearSquare Linearization = 0x08

	// LinearCube is x cubed.
	LinearCube Linearization = 0x09

	// LinearSqrt is the square root.
	LinearSqrt Linearization = 0x0A

	// LinearCubeRoot is the cube root.
	LinearCubeRoot Linearization = 0x0B
)

// unitNames are the short names of the units gpsu reads.
var unitNames = map[Unit]string{
	UnitUnspecified: "",
	UnitCelsius:     "degrees C",
	UnitFahrenheit:  "degrees F",
	UnitKelvin:      "degrees K",
	UnitVolts:       "Volts",
	UnitAmps:        "Amps",
	UnitWatts:       "Watts",
	UnitRPM:         "RPM",
}

// String names the unit, such as "degrees C" or "RPM".
//
// Returns:
//   - string: the name, or "unit N" for a code gpsu does not name.
func (u Unit) String() string {
	if name, ok := unitNames[u]; ok {
		return name
	}

	return fmt.Sprintf("unit %d", uint8(u))
}
