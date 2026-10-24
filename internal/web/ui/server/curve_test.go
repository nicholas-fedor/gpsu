// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestCurveCard covers the curve a server runs with its revisions. The
// revision that runs is marked. An admin may roll back to each other one.
// An admin may also go back to the configured curve and pin. The configured
// curve shows beneath a revision.
func TestCurveCard(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, curveCard(CurveCard{
		Chart: &chart.Curve{
			Points: []chart.CurvePoint{{Temp: 40, Percent: 10}}, Configured: []chart.CurvePoint{{Temp: 40, Percent: 20}},
			Width: 600, Height: 240,
		},
		Running: "Current curve: revision 3", CanChange: true, Learning: true,
		Revisions: []Revision{
			{ID: "3", Date: "2026-10-22 09:00", Reason: "quieter", Author: "nick", Running: true},
			{ID: "2", Date: "2026-10-21 09:00", Reason: "first", Author: "nick"},
		},
	}, "r730xd", "token"))

	for _, part := range []string{
		"Current curve: revision 3", `action="/servers/r730xd/curve/rollback"`, `name="revision" value="0"`,
		"Use template curve", `name="revision" value="2"`, "Roll back", `action="/servers/r730xd/curve/pin"`,
		">Current</span>", `stroke-dasharray="6 4"`, "Template</span>", `name="_csrf" value="token"`,
		">Learning</span>", `action="/servers/r730xd/curve/unlearn"`, "Turn off learning",
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, `name="revision" value="3"`, "the running revision has no rollback")
}

// TestCurveCardReadOnly covers a pinned curve for a caller who may not
// change it. No revision exists yet. Nothing offers a change.
func TestCurveCardReadOnly(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, curveCard(CurveCard{
		Running: "Current curve: template", Pinned: true, Configured: true,
	}, "r730xd", "token"))

	assert.Contains(t, html, "Pinned")
	assert.NotContains(t, html, ">Learning</span>")
	assert.Contains(t, html, "No revisions yet.")
	assert.NotContains(t, html, "<form")
}
