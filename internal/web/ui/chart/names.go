// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"cmp"
	"slices"
)

// lineName names a line or a limit beside its right end.
type lineName struct {
	// legendRow is the name and how its line draws.
	legendRow

	// y is the name's baseline.
	y float64
}

// names names the drawn lines and then the limits. Each name stands at the
// height of its line's last point.
//
// Parameters:
//   - geometry: the geometry so far, with the lines and limits.
//
// Returns:
//   - []lineName: the names.
func (c *Chart) names(geometry *plot) []lineName {
	names := make([]lineName, 0, len(c.Lines)+len(c.Limits))

	for i := range c.Lines {
		line := &c.Lines[i]
		if len(line.Points) == 0 || geometry.axisOf(line.Unit) == nil {
			continue
		}

		last := line.Points[len(line.Points)-1].Avg

		names = append(names, lineName{
			legendRow: line.legendRow(), y: geometry.frame.y(last, geometry.axisOf(line.Unit)) + labelBaseline,
		})
	}

	for _, limit := range geometry.limits {
		names = append(names, lineName{
			label: limit.text, color: colorLimit, dashed: true, y: limit.y + labelBaseline,
		})
	}

	return names
}

// legendRow returns the line's name and how it draws.
//
// Returns:
//   - legendRow: the name.
func (l *Line) legendRow() legendRow {
	return legendRow{label: l.Label, color: l.Color, dashed: l.Dashed}
}

// spread sorts names from top to bottom and moves those closer than 12 pixels
// apart, downward first. Any that would fall too low move back up.
//
// Parameters:
//   - names: the names. They keep their order and places.
//   - lowest: the lowest baseline a name may have.
//
// Returns:
//   - []lineName: the moved names.
func spread(names []lineName, lowest float64) []lineName {
	moved := slices.SortedStableFunc(slices.Values(names), func(a, b lineName) int { return cmp.Compare(a.y, b.y) })

	for i := 1; i < len(moved); i++ {
		moved[i].y = max(moved[i].y, moved[i-1].y+endSpacing)
	}

	for i := len(moved) - 1; i >= 0 && moved[i].y > lowest; i-- {
		moved[i].y = lowest

		lowest -= endSpacing
	}

	return moved
}
