// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
)

// TestSelectorMatches covers each field and their combination.
func TestSelectorMatches(t *testing.T) {
	t.Parallel()

	sensor := sdr.FullSensor{Name: "Temp", Number: 0x0E, Entity: sdr.EntityProcessor, EntityInstance: 1}
	number, entity, one, two := uint8(0x0E), uint8(3), uint8(1), uint8(2)

	assert.True(t, Selector{Number: &number}.Matches(sensor))
	assert.True(t, Selector{Entity: &entity, Instance: &one}.Matches(sensor))
	assert.True(t, Selector{Name: "Temp"}.Matches(sensor))
	assert.False(t, Selector{Entity: &entity, Instance: &two}.Matches(sensor))
	assert.False(t, Selector{Name: "Inlet Temp"}.Matches(sensor))
	assert.False(t, Selector{}.Matches(sensor), "a zero selector matches nothing")
}

// TestSensorsValidate covers the defaults and each rejection.
func TestSensorsValidate(t *testing.T) {
	t.Parallel()

	require.NoError(t, DefaultSensors().Validate())
	require.ErrorIs(t, Sensors{}.Validate(), ErrSelector)
	require.ErrorIs(t, Sensors{CPUs: []Selector{{}}}.Validate(), ErrSelector)
}
