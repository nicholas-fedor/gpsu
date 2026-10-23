// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fakebmc

import (
	"strconv"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
)

// Sensor numbers of the R730xd-like profile. They follow the numbers a 13th
// generation PowerEdge reports such as 04h for the inlet temperature.
const (
	// R730xdExhaust is the exhaust temperature sensor.
	R730xdExhaust uint8 = 0x01

	// R730xdInlet is the inlet temperature sensor.
	R730xdInlet uint8 = 0x04

	// R730xdCPU1 is the first processor's temperature sensor.
	R730xdCPU1 uint8 = 0x0E

	// R730xdCPU2 is the second processor's temperature sensor.
	R730xdCPU2 uint8 = 0x0F

	// R730xdFan1 is the first of six consecutively numbered fan sensors.
	R730xdFan1 uint8 = 0x30

	// R730xdPower is the system power consumption sensor.
	R730xdPower uint8 = 0x77
)

// Idle readings and thresholds of the profile. Temperatures are in degrees
// Celsius.
const (
	exhaustIdle, exhaustCritical, exhaustWarning = 31, 75, 70
	inletIdle, inletCritical, inletWarning       = 22, 42, 38
	cpu1Idle, cpu2Idle                           = 40, 42
	cpuCritical, cpuWarning                      = 90, 85
	cpu2Instance                                 = 2

	// fanCount is the number of fans.
	fanCount = 6

	// fanM converts raw fan readings to RPM: 30 raw is 3,600 RPM.
	fanM = 120

	// fanIdle and fanLowCritical are raw fan readings.
	fanIdle, fanLowCritical = 30, 5

	// powerM converts raw power readings to watts: 8 raw is 112 W.
	powerM = 14

	// powerIdle is the raw power reading.
	powerIdle = 8

	// thresholdSensor is the threshold event/reading type code. IPMI v2.0 rev
	// 1.1 Table 42-1.
	thresholdSensor = 0x01

	// upperReadable marks the upper critical and non-critical thresholds as
	// readable. IPMI v2.0 rev 1.1 Table 43-1, byte 20.
	upperReadable = 0x18

	// lowerCriticalReadable marks the lower critical threshold as readable.
	lowerCriticalReadable = 0x02

	// bmcOwner is the BMC's slave address. The BMC owns every sensor.
	bmcOwner = 0x20
)

// DCMI power statistics of the profile in watts.
const (
	powerNow, powerMin, powerMax, powerAverage = 112, 98, 180, 115

	// powerTimestamp is an arbitrary IPMI timestamp.
	powerTimestamp = 1_800_000_000
)

// R730xdSensors returns sensors shaped like a PowerEdge R730xd's at idle
// readings. There are four temperatures: the exhaust, the inlet, and two CPUs.
// Six fans and the power consumption follow.
//
// The names, numbers, and entities follow what a 13th generation PowerEdge
// reports. The conversion factors and thresholds are plausible stand-ins.
// They are not copied from a real repository.
//
// Returns:
//   - []Sensor: the sensors.
func R730xdSensors() []Sensor {
	sensors := []Sensor{
		temperature("Exhaust Temp", R730xdExhaust, sdr.EntitySystemBoard, 1,
			exhaustIdle, exhaustCritical, exhaustWarning),
		temperature("Inlet Temp", R730xdInlet, sdr.EntitySystemBoard, 1, inletIdle, inletCritical, inletWarning),
		temperature("Temp", R730xdCPU1, sdr.EntityProcessor, 1, cpu1Idle, cpuCritical, cpuWarning),
		temperature("Temp", R730xdCPU2, sdr.EntityProcessor, cpu2Instance, cpu2Idle, cpuCritical, cpuWarning),
	}

	for index := range uint8(fanCount) {
		sensors = append(sensors, fan(index+1))
	}

	return append(sensors, power())
}

// R730xdPowerReading returns a DCMI power reading to match the profile.
//
// Returns:
//   - *dcmi.PowerReading: 112 W now, 98 W to 180 W over the last hour.
func R730xdPowerReading() *dcmi.PowerReading {
	return &dcmi.PowerReading{
		Period:    time.Hour,
		Timestamp: powerTimestamp,
		Current:   powerNow,
		Minimum:   powerMin,
		Maximum:   powerMax,
		Average:   powerAverage,
		Active:    true,
	}
}

// temperature returns a 2's complement Celsius temperature sensor.
//
// Parameters:
//   - name: the sensor ID string.
//   - number: the sensor number.
//   - entity: the monitored entity.
//   - instance: the entity instance.
//   - raw: the raw reading in degrees.
//   - critical: the upper critical threshold in degrees.
//   - warning: the upper non-critical threshold in degrees.
//
// Returns:
//   - Sensor: the sensor.
func temperature(name string, number uint8, entity sdr.EntityID, instance, raw, critical, warning uint8) Sensor {
	record := base(name, number, entity, instance, sdr.SensorTemperature, sdr.UnitCelsius)

	record.Factors = factors(1, sdr.FormatTwosComplement)
	record.Thresholds.Readable = upperReadable
	record.Thresholds.UpperCritical = critical
	record.Thresholds.UpperNonCritical = warning

	return Sensor{Record: record, Raw: raw, Unavailable: false}
}

// fan returns a fan speed sensor.
//
// Parameters:
//   - instance: the fan's number counted from 1.
//
// Returns:
//   - Sensor: the sensor.
func fan(instance uint8) Sensor {
	name := "Fan" + strconv.Itoa(int(instance)) + " RPM"

	record := base(name, R730xdFan1+instance-1, sdr.EntityFan, instance, sdr.SensorFan, sdr.UnitRPM)

	record.Factors = factors(fanM, sdr.FormatUnsigned)
	record.Thresholds.Readable = lowerCriticalReadable
	record.Thresholds.LowerCritical = fanLowCritical

	return Sensor{Record: record, Raw: fanIdle, Unavailable: false}
}

// power returns the system power consumption sensor.
//
// Returns:
//   - Sensor: the sensor.
func power() Sensor {
	record := base("Pwr Consumption", R730xdPower, sdr.EntitySystemBoard, 1, sdr.SensorCurrent, sdr.UnitWatts)

	record.Factors = factors(powerM, sdr.FormatUnsigned)

	return Sensor{Record: record, Raw: powerIdle, Unavailable: false}
}

// base returns a threshold sensor record owned by the BMC. It has no
// thresholds and zero factors for the caller to fill in.
//
// Parameters:
//   - name: the sensor ID string.
//   - number: the sensor number.
//   - entity: the monitored entity.
//   - instance: the entity instance.
//   - sensorType: the sensor type.
//   - unit: the base unit.
//
// Returns:
//   - sdr.FullSensor: the record.
func base(
	name string, number uint8, entity sdr.EntityID, instance uint8, sensorType sdr.SensorType, unit sdr.Unit,
) sdr.FullSensor {
	return sdr.FullSensor{
		Name: name,
		Thresholds: sdr.Thresholds{
			Readable: 0, UpperNonRecoverable: 0, UpperCritical: 0, UpperNonCritical: 0,
			LowerNonRecoverable: 0, LowerCritical: 0, LowerNonCritical: 0,
		},
		Factors:          factors(0, sdr.FormatUnsigned),
		RecordID:         0,
		OwnerID:          bmcOwner,
		OwnerLUN:         0,
		Number:           number,
		Entity:           entity,
		EntityInstance:   instance,
		Type:             sensorType,
		EventReadingType: thresholdSensor,
		Unit:             unit,
		ModifierUnit:     sdr.UnitUnspecified,
		Percentage:       false,
	}
}

// factors returns linear conversion factors with no offset or exponents.
//
// Parameters:
//   - m: the multiplier.
//   - format: the analog data format.
//
// Returns:
//   - sdr.Factors: the factors.
func factors(m int16, format sdr.AnalogFormat) sdr.Factors {
	return sdr.Factors{M: m, B: 0, RExp: 0, BExp: 0, Format: format, Linearization: sdr.Linear}
}
