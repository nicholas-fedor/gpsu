// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package sdr

import (
	"math"

	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Factors convert a sensor's raw readings to units.
//
// See IPMI v2.0 rev 1.1 §36.3, "Sensor Reading Conversion Formula":
//
//	y = L[(M*x + B*10^K1) * 10^K2]
//
// where K1 is BExp and K2 is RExp.
type Factors struct {
	// M is the signed 10-bit multiplier.
	M int16

	// B is the signed 10-bit offset.
	B int16

	// RExp is the signed 4-bit result exponent K2.
	RExp int8

	// BExp is the signed 4-bit B exponent K1.
	BExp int8

	// Format is how the raw reading is encoded.
	Format AnalogFormat

	// Linearization is the function L.
	Linearization Linearization
}

// signBit8 is the sign bit of a raw 8-bit reading.
const signBit8 = 0x80

// linearizations are the functions L gpsu implements. IPMI v2.0 rev 1.1 Table
// 43-1, byte 24.
var linearizations = map[Linearization]func(float64) float64{
	Linear:         func(v float64) float64 { return v },
	LinearLn:       math.Log,
	LinearLog10:    math.Log10,
	LinearLog2:     math.Log2,
	LinearExp:      math.Exp,
	LinearExp10:    func(v float64) float64 { return math.Pow(10, v) },
	LinearExp2:     math.Exp2,
	LinearInverse:  func(v float64) float64 { return 1 / v },
	LinearSquare:   func(v float64) float64 { return v * v },
	LinearCube:     func(v float64) float64 { return v * v * v },
	LinearSqrt:     math.Sqrt,
	LinearCubeRoot: math.Cbrt,
}

// Convert returns a raw reading in the sensor's units.
//
// Parameters:
//   - raw: the reading byte from Get Sensor Reading.
//
// Returns:
//   - float64: the converted value.
//   - bool: false when the sensor has no analog reading or uses a
//     linearization gpsu does not implement such as an OEM one. It is also
//     false for a result that isn't a finite number, such as 1/0.
func (f Factors) Convert(raw uint8) (float64, bool) {
	x, ok := f.decode(raw)
	if !ok {
		return 0, false
	}

	linear := (float64(f.M)*x + float64(f.B)*math.Pow10(int(f.BExp))) * math.Pow10(int(f.RExp))

	return f.Linearization.apply(linear)
}

// decode returns the raw reading as a number. It honors the analog format.
//
// Parameters:
//   - raw: the reading byte.
//
// Returns:
//   - float64: the signed or unsigned value.
//   - bool: false for [FormatNone].
func (f Factors) decode(raw uint8) (float64, bool) {
	switch f.Format {
	case FormatUnsigned:
		return float64(raw), true
	case FormatOnesComplement:
		if raw&signBit8 != 0 {
			return -float64(^raw), true
		}

		return float64(raw), true
	case FormatTwosComplement:
		return float64(int8(raw)), true //nolint:gosec // The reading is a 2's complement byte.
	case FormatNone:
		return 0, false
	default:
		return 0, false
	}
}

// apply runs the linearization function. IPMI v2.0 rev 1.1 Table 43-1, byte
// 24.
//
// Parameters:
//   - value: the linear result.
//
// Returns:
//   - float64: L(value).
//   - bool: false for an OEM or reserved function, or a result that isn't a
//     finite number.
func (l Linearization) apply(value float64) (float64, bool) {
	function, ok := linearizations[l]
	if !ok {
		return 0, false
	}

	result := function(value)
	if !util.Finite(result) {
		return 0, false
	}

	return result, true
}
