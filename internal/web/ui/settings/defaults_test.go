// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestDefaultsPage covers the Defaults page. A pick offers each choice as a
// checkbox. A choice that is offered is checked. A field selects its current
// choice and ties its label to the select. Changed defaults say so. The
// reset form warns what it does.
func TestDefaultsPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, DefaultsPage(Defaults{
		Notice: "Defaults saved.", Error: "", CSRFToken: "token", Changed: true,
		Tabs: []Tab{{Label: "Defaults", Href: "/settings/defaults", Active: true}},
		Cards: []Card{{
			ID: "overrides", Title: "Overrides",
			Picks: []Pick{{Name: "presets", Label: "Durations offered", Choices: []Choice{
				{Value: "1h0m0s", Label: "1 hour", Chosen: true}, {Value: "2h0m0s", Label: "2 hours", Chosen: false},
			}}},
			Fields: []Field{{
				Name: "longest", Label: "Longest allowed", Tip: "Capped at 24 hours.", Value: "2h0m0s",
				Options: []Option{{Value: "1h0m0s", Label: "1 hour"}, {Value: "2h0m0s", Label: "2 hours"}},
			}},
		}},
	}))

	for _, part := range []string{
		"Defaults saved.", "Changed from the defaults", `aria-labelledby="overrides-title"`,
		`name="presets" value="1h0m0s" checked`, `<label for="field-longest">Longest allowed</label>`,
		`id="field-longest" name="longest"`, `<option value="2h0m0s" selected>2 hours</option>`,
		`popovertarget="tip-longest"`, `action="/settings/defaults/reset"`, `name="_csrf" value="token"`,
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, `name="presets" value="2h0m0s" checked`)
}

// TestDefaultsPageUnchanged covers built-in defaults. They do not say they
// changed.
func TestDefaultsPageUnchanged(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, DefaultsPage(Defaults{
		Notice: "", Error: "", CSRFToken: "token", Tabs: nil, Cards: nil, Changed: false,
	}))

	assert.NotContains(t, html, "Changed from the defaults")
}
