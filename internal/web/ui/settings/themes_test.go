// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestThemesPage covers the Themes page. A bundled theme credits its author
// and links its home. An added theme may be edited and deleted. A theme
// gpsu ships may not. A theme with raised colors says how many. The
// defaults form marks its choices. A pending deletion asks first.
func TestThemesPage(t *testing.T) {
	t.Parallel()

	view := Themes{
		Deleting: nil, Notice: "Saved.", Error: "", CSRFToken: "token", Summary: "2 themes · 1 built in · 1 added here",
		Tabs: []Tab{{Label: "Themes", Href: "/settings/themes", Active: true}},
		Rows: []ThemeRow{
			{
				Credit: &ThemeCredit{
					Line: "Zeno Rocha · MIT License", Copyright: "Copyright (c) 2023 Dracula Theme",
					URL: "https://github.com/dracula/dracula-theme", Host: "github.com/dracula/dracula-theme",
				},
				ID: "dracula", Name: "Dracula", Note: "Default dark", Kind: "Dark", Source: "Built in",
				Fixed: "1 color fixed", Swatches: []string{"#21222C", "#282A36"}, Builtin: true,
			},
			{ID: "custom-1", Name: "Night", Kind: "Dark", Source: "Added here", Swatches: []string{"#000000"}},
		},
		Defaults: ThemeDefaults{
			Mode: "dark", Light: "gpsu-light", Dark: "dracula",
			LightOptions: []Option{{Value: "gpsu-light", Label: "gpsu Light"}},
			DarkOptions:  []Option{{Value: "dracula", Label: "Dracula"}, {Value: "custom-1", Label: "Night"}},
		},
	}

	html := uitest.Render(t, ThemesPage(view))

	for _, part := range []string{
		"Saved.", "2 themes · 1 built in · 1 added here", `popovertarget="credit-dracula"`, "Zeno Rocha · MIT License",
		`href="https://github.com/dracula/dracula-theme" rel="noopener noreferrer"`, "Default dark", "1 color fixed",
		`<rect x="17.5" y="0.5" width="13" height="13" rx="3" fill="#282A36"`, `href="/settings/themes/custom-1"`,
		`href="/settings/themes?delete=custom-1"`, `name="mode" value="dark" checked`, `<option value="dracula" selected>`,
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, `href="/settings/themes/dracula"`)
	assert.NotContains(t, html, "alertdialog")

	view.Deleting = &view.Rows[1]
	html = uitest.Render(t, ThemesPage(view))
	assert.Contains(t, html, "Delete Night?")
	assert.Contains(t, html, `action="/settings/themes/custom-1/delete"`)
}

// TestImportDialog covers the import dialog. It first asks for a file and
// lists the formats. With a file read, it shows the theme's colors and what
// gpsu changed. It carries the theme to import.
func TestImportDialog(t *testing.T) {
	t.Parallel()

	view := Themes{Import: &ThemeImport{Error: "That file cannot be read."}, CSRFToken: "token"}

	html := uitest.Render(t, ThemesPage(view))
	assert.Contains(t, html, `enctype="multipart/form-data"`)
	assert.Contains(t, html, "That file cannot be read.")
	assert.Contains(t, html, "Ghostty theme")
	assert.Contains(t, html, `href="/settings/themes?import=1"`)

	view.Import = &ThemeImport{
		Name: "Kanagawa", Kind: "dark", Notice: "gpsu read the file in the Ghostty format.", Document: `{"name":"K"}`,
		Swatches: []string{"#1F1F28"},
	}

	html = uitest.Render(t, ThemesPage(view))

	for _, part := range []string{
		`action="/settings/themes/import/confirm"`, `name="document" value="{&#34;name&#34;:&#34;K&#34;}"`,
		`value="Kanagawa"`, `name="kind" value="dark" checked`, "gpsu read the file in the Ghostty format.", `fill="#1F1F28"`,
	} {
		assert.Contains(t, html, part)
	}

	assert.NotContains(t, html, `type="file"`)
}
