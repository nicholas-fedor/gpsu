// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestEditorDialog covers the widget editor. Its type, server, range, and
// options show as chosen. Series group by category with the widget's own
// checked. Applying and choosing a server name the widget.
func TestEditorDialog(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, editorDialog(Editor{
		ID: "w1", Type: "value", Title: "Inlet", Server: "r730xd", Range: "24h", HandoffLines: true,
		ShadeAnticipation: true,
		Servers:           []Choice{{Value: "r720", Label: "r720"}, {Value: "r730xd", Label: "r730xd"}},
		Ranges:            []Choice{{Value: "1h", Label: "1 hour"}, {Value: "24h", Label: "24 hours"}},
		Groups: []MetricGroup{{Label: "Temperatures", Metrics: []Metric{
			{Value: "cpu_max|", Label: "CPU hottest", Chosen: true}, {Value: "inlet|", Label: "Inlet"},
		}}},
	}))

	for _, part := range []string{
		"Edit widget", `name="editor.type" value="value" checked`, `name="editor.title" value="Inlet"`,
		`<option value="r730xd" selected>r730xd</option>`, `value="pick:w1"`, "Temperatures",
		`value="cpu_max|" checked`, `name="editor.range" value="24h" checked`,
		`name="editor.handoffLines" value="on" checked`, `name="editor.shadeAnticipation" value="on" checked`,
		`value="apply:w1"`, `value="close" formnovalidate`,
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, `value="inlet|" checked`)
	assert.Contains(t, uitest.Render(t, editorDialog(Editor{ID: "w2"})), "Your role can't chart any metrics for this server.")
}
