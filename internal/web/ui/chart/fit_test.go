// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestFits covers the widths a chart adapts at. They run from narrow to wide.
// Each one's classes name its own width.
func TestFits(t *testing.T) {
	t.Parallel()

	assert.True(t, slices.IsSortedFunc(fits, func(a, b fit) int { return int(a.width - b.width) }))

	for _, step := range fits {
		width := fmt.Sprintf("-[%gpx]/", step.width)
		assert.Equal(t, "hidden @min"+width+"plot:inline", step.shownFrom)
		assert.Equal(t, "@min"+width+"plot:[&_.slides]:[transform:translateX(0)]", step.panelFrom)
		assert.Equal(t, "@max"+width+"plot:[&_.beside]:[transform:translateX(0)]", step.panelBelow)
		assert.Equal(t, "hidden @min"+width+"chart:block", step.besideFrom)
		assert.Equal(t, "@min"+width+"chart:hidden", step.belowUnder)
	}
}

// TestFitOf covers choosing a width. It is the narrowest one with the room
// needed. Something wider than all of them never fits. Its names stay below the
// plot and its hover panels slide at every width.
func TestFitOf(t *testing.T) {
	t.Parallel()

	for needed, want := range map[float64]float64{0: 128, 128: 128, 128.1: 192, 1024: 1024} {
		assert.InDelta(t, want, fitOf(needed).width, 0, "%v pixels", needed)
	}

	never := fitOf(1024.1)
	assert.True(t, math.IsInf(never.width, 1))
	assert.Equal(t, "hidden", never.shownFrom)
	assert.Empty(t, never.panelFrom)
	assert.Equal(t, "[&_.beside]:[transform:translateX(0)]", never.panelBelow)
	assert.Equal(t, "hidden", never.besideFrom)
	assert.Empty(t, never.belowUnder)
}

// TestTextWidth covers a text's width. A character counts once however many
// bytes it takes.
func TestTextWidth(t *testing.T) {
	t.Parallel()

	assert.InDelta(t, 4*charWidth, textWidth("40°C"), 1e-9)
	assert.Zero(t, textWidth(""))
}
