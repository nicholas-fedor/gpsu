// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestTiles covers a reading's tile with its value and note. A gauge shows
// the reading against its hand-off limit.
func TestTiles(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, Tiles([]Tile{
		{Label: "CPU", Value: "56", Unit: "°C", Note: "of 75 °C", Gauge: &Gauge{Fill: 74.67, Mark: 100}},
		{Label: "Fans", Value: "3600", Unit: "RPM"},
	}))
	assert.Contains(t, html, ">56<")
	assert.Contains(t, html, "of 75 °C")
	assert.Contains(t, html, `width="74.7"`)
	assert.Contains(t, html, `x="99.2"`)
	assert.Contains(t, html, ">3600<")
	assert.Empty(t, uitest.Render(t, Tiles(nil)))
}
