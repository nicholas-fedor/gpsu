// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package sdr

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestConvert covers the formula y = L[(Mx + B*10^K1) * 10^K2] of IPMI v2.0
// rev 1.1 §36.3 with values worked out by hand. It also covers each analog
// format and the readings that cannot be converted.
func TestConvert(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		factors Factors
		raw     uint8
		want    float64
		ok      bool
	}{
		{name: "fan RPM", factors: Factors{M: 120, Format: FormatUnsigned}, raw: 30, want: 3600, ok: true},
		{name: "signed temperature", factors: Factors{M: 1, Format: FormatTwosComplement}, raw: 0xF6, want: -10, ok: true},
		{name: "1's complement", factors: Factors{M: 1, Format: FormatOnesComplement}, raw: 0xFE, want: -1, ok: true},
		{
			name:    "offset and exponents",
			factors: Factors{M: 3, B: 5, RExp: -1, BExp: 1, Format: FormatUnsigned},
			raw:     10, want: 8, ok: true,
		},
		{name: "square", factors: Factors{M: 1, Format: FormatUnsigned, Linearization: LinearSquare}, raw: 3, want: 9, ok: true},
		{name: "inverse", factors: Factors{M: 1, Format: FormatUnsigned, Linearization: LinearInverse}, raw: 4, want: 0.25, ok: true},
		{name: "exp10", factors: Factors{M: 1, Format: FormatUnsigned, Linearization: LinearExp10}, raw: 2, want: 100, ok: true},
		{name: "no analog reading", factors: Factors{M: 1, Format: FormatNone}, raw: 1, ok: false},
		{name: "one divided by zero", factors: Factors{M: 1, Format: FormatUnsigned, Linearization: LinearInverse}, raw: 0, ok: false},
		{name: "logarithm of zero", factors: Factors{M: 1, Format: FormatUnsigned, Linearization: LinearLn}, raw: 0, ok: false},
		{
			name:    "root of a negative",
			factors: Factors{M: 1, Format: FormatTwosComplement, Linearization: LinearSqrt},
			raw:     0xF6, ok: false,
		},
		{name: "OEM linearization", factors: Factors{M: 1, Format: FormatUnsigned, Linearization: 0x70}, raw: 1, ok: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, ok := test.factors.Convert(test.raw)

			assert.Equal(t, test.ok, ok)
			assert.InDelta(t, test.want, got, 1e-9)
		})
	}
}

// TestEveryLinearization covers each function of Table 43-1, byte 24, at a
// point where the result is easy to check.
func TestEveryLinearization(t *testing.T) {
	t.Parallel()

	for linearization, want := range map[Linearization]float64{
		Linear: 8, LinearLn: 2.0794415416798357, LinearLog10: 0.9030899869919435, LinearLog2: 3,
		LinearExp: 2980.9579870417283, LinearExp10: 1e8, LinearExp2: 256, LinearInverse: 0.125,
		LinearSquare: 64, LinearCube: 512, LinearSqrt: 2.8284271247461903, LinearCubeRoot: 2,
	} {
		got, ok := Factors{M: 1, Format: FormatUnsigned, Linearization: linearization}.Convert(8)

		assert.True(t, ok)
		assert.InEpsilon(t, want, got, 1e-12, "linearization %d", linearization)
	}
}

// TestUnitString covers named units and the fallback.
func TestUnitString(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "RPM", UnitRPM.String())
	assert.Equal(t, "degrees C", UnitCelsius.String())
	assert.Equal(t, "unit 17", Unit(17).String())
}
