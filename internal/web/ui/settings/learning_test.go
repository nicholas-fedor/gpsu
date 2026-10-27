// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestLearningPage covers the Learning page. Each field shows its value and
// its bounds. The window offers its choices. The time names its zone. The
// form carries the CSRF token.
func TestLearningPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, LearningPage(Learning{
		Notice: "Learning settings saved.", Error: "", CSRFToken: "token",
		Tabs: []Tab{{Label: "Learning", Href: "/settings/learning", About: "", Active: true}},
		Form: LearningForm{
			Target: "70", Margin: "3", Step: "2", MinWindows: "3", At: "04:00", Zone: "UTC",
			Window: Field{
				Name: "windowDays", Label: "Window", Tip: "", Value: "7",
				Options: []Option{{Value: "1", Label: "1 day"}, {Value: "7", Label: "7 days"}},
			},
		},
	}))

	for _, part := range []string{
		"Learning settings saved.", `action="/settings/learning"`, `name="_csrf" value="token"`,
		`name="target" value="70" min="40" max="95" step="0.5"`, `name="minWindows" value="3" min="1" max="100" step="1"`,
		`<option value="7" selected>7 days</option>`, `type="time" name="at" value="04:00"`,
		"Learning runs each day at this time in gpsu's time zone, UTC.", "Where learning runs",
	} {
		assert.Contains(t, html, part)
	}
}
