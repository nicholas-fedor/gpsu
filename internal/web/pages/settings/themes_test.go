// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"bytes"
	"errors"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/settings/mocks"
)

// TestShowThemes covers the Themes page. It lists every theme with its
// colors and source. A bundled theme credits its author. The defaults form
// starts on the site's defaults. A theme gpsu ships has no delete dialog.
func TestShowThemes(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)

	reply := h.page.Get(t, "/settings/themes?done=defaults&delete=dracula")
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"Default themes saved.", "27 themes · 27 built in · 0 added here", "Default light", "Default dark",
		`popovertarget="credit-dracula"`, "Copyright (c) 2023 Dracula Theme", `href="https://github.com/dracula/dracula-theme"`,
		`fill="#282A36"`, `action="/settings/themes/dracula/duplicate"`, `href="/settings/themes/dracula/export"`,
		`<option value="gpsu-light" selected>`, `name="mode" value="system" checked`, "1 color fixed",
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.NotContains(t, reply.Body, "alertdialog", "gpsu's own themes cannot be deleted")
	assert.NotContains(t, reply.Body, `href="/settings/themes/dracula"`, "gpsu's own themes are not edited")
	assert.Equal(t, http.StatusForbidden, newFixture(t, auth.RoleOperator).page.Get(t, "/settings/themes").Status)
}

// TestSaveThemeDefaults covers the defaults form. Valid defaults are saved.
// A dark theme as the light default is refused with the reason.
func TestSaveThemeDefaults(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)

	reply := h.page.Post(t, "/settings/themes/defaults",
		url.Values{"mode": {"dark"}, "light": {"github-light"}, "dark": {"nord"}})
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/themes?done=defaults", reply.Header.Get("Location"))

	defaults, err := h.themes.Defaults(t.Context())
	require.NoError(t, err)
	assert.Equal(t, theme.Choice{Mode: theme.ModeDark, Light: "github-light", Dark: "nord"}, defaults)

	reply = h.page.Post(t, "/settings/themes/defaults", url.Values{"mode": {"dark"}, "light": {"nord"}, "dark": {"nord"}})
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. Pick a light theme.")
}

// TestThemeEditor covers a theme from copy to deletion. A copy opens in the
// editor. A preview draws the sent colors without saving them. A save keeps
// the palette and the overrides sent. An export sends the theme as a file. A
// name another theme has is refused. Deleting asks first and then removes it.
func TestThemeEditor(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)

	reply := h.page.Post(t, "/settings/themes/dracula/duplicate", url.Values{})
	require.Equal(t, http.StatusSeeOther, reply.Status)

	location := reply.Header.Get("Location")
	require.True(t, strings.HasPrefix(location, "/settings/themes/custom-"), location)

	editor := strings.TrimSuffix(location, "?done=duplicated")
	id := strings.TrimPrefix(editor, "/settings/themes/")

	reply = h.page.Get(t, location)
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"Theme copied. Edit it below.", `value="Dracula copy"`, `name="palette.accent" value="#bd93f9"`,
		`name="kind" value="dark" checked`, "accent on surface", "Advanced · 36 tokens", `fill="#BD93F9"`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	sent := url.Values{
		"name": {"Night"}, "kind": {"dark"}, "palette.accent": {"#ff79c6"}, "palette.text": {"not a color"},
		"override.accent-hover": {"on"}, "value.accent-hover": {"#ffb86c"}, "value.knob": {"#000000"},
	}

	reply = h.page.Post(t, editor+"/preview", sent)
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "Preview only. Save to keep these colors.")
	assert.Contains(t, reply.Body, `name="palette.accent" value="#ff79c6"`)

	unchanged, err := h.themes.Entry(t.Context(), id)
	require.NoError(t, err)
	assert.Equal(t, "Dracula copy", unchanged.Theme.Name, "a preview saves nothing")

	reply = h.page.Post(t, editor, sent)
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, editor+"?done=saved", reply.Header.Get("Location"))

	saved, err := h.themes.Entry(t.Context(), id)
	require.NoError(t, err)
	assert.Equal(t, "Night", saved.Theme.Name)
	assert.Equal(t, "#FF79C6", saved.Theme.Palette[theme.RoleAccent].Hex())
	assert.Equal(t, "#F8F8F2", saved.Theme.Palette[theme.RoleText].Hex(), "a color that does not parse stays")
	assert.Equal(t, theme.Colors{theme.AccentHover: saved.Theme.Overrides[theme.AccentHover]}, saved.Theme.Overrides)
	assert.Equal(t, "#FFB86C", saved.Theme.Overrides[theme.AccentHover].Hex())

	reply = h.page.Get(t, editor+"/export")
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Equal(t, `attachment; filename="night.json"`, reply.Header.Get("Content-Disposition"))
	assert.Contains(t, reply.Body, `"format": "gpsu-theme"`)

	sent.Set("name", "dracula")
	reply = h.page.Post(t, editor, sent)
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. Another theme has that name.")

	sent.Set("kind", "dim")
	sent.Set("name", "Night")
	reply = h.page.Post(t, editor, sent)
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. The kind must be light or dark.")

	reply = h.page.Get(t, "/settings/themes?delete="+id)
	assert.Contains(t, reply.Body, "Delete Night?")

	reply = h.page.Post(t, editor+"/delete", url.Values{})
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/themes?done=deleted", reply.Header.Get("Location"))

	for _, target := range []string{editor, "/settings/themes/dracula", "/settings/themes/gone/export"} {
		assert.Equal(t, http.StatusNotFound, h.page.Get(t, target).Status, target)
	}

	for _, target := range []string{
		editor, editor + "/preview", editor + "/delete", "/settings/themes/dracula/delete",
		"/settings/themes/gone/duplicate",
	} {
		assert.Equal(t, http.StatusNotFound, h.page.Post(t, target, url.Values{}).Status, target)
	}
}

// TestThemesFailures covers themes that cannot be read or changed. Each is
// an error.
func TestThemesFailures(t *testing.T) {
	t.Parallel()

	gone := errors.New("database gone")

	for name, test := range map[string]struct {
		expect func(*mocks.MockThemes)
		send   func(*pagetest.Harness) int
	}{
		"catalog": {
			expect: func(m *mocks.MockThemes) { m.EXPECT().Catalog(mock.Anything).Return(nil, gone) },
			send:   func(h *pagetest.Harness) int { return h.Get(t, "/settings/themes").Status },
		},
		"defaults": {
			expect: func(m *mocks.MockThemes) {
				m.EXPECT().Catalog(mock.Anything).Return(nil, nil)
				m.EXPECT().Defaults(mock.Anything).Return(theme.Choice{}, gone)
			},
			send: func(h *pagetest.Harness) int { return h.Get(t, "/settings/themes").Status },
		},
		"save defaults": {
			expect: func(m *mocks.MockThemes) {
				m.EXPECT().SaveDefaults(mock.Anything, mock.Anything, mock.Anything).Return(gone)
			},
			send: func(h *pagetest.Harness) int { return h.Post(t, "/settings/themes/defaults", url.Values{}).Status },
		},
		"entry": {
			expect: func(m *mocks.MockThemes) { m.EXPECT().Entry(mock.Anything, "t1").Return(theme.Entry{}, gone) },
			send:   func(h *pagetest.Harness) int { return h.Get(t, "/settings/themes/t1").Status },
		},
		"export": {
			expect: func(m *mocks.MockThemes) { m.EXPECT().Entry(mock.Anything, "t1").Return(theme.Entry{}, gone) },
			send:   func(h *pagetest.Harness) int { return h.Get(t, "/settings/themes/t1/export").Status },
		},
		"duplicate": {
			expect: func(m *mocks.MockThemes) { m.EXPECT().Duplicate(mock.Anything, mock.Anything, "t1").Return("", gone) },
			send: func(h *pagetest.Harness) int {
				return h.Post(t, "/settings/themes/t1/duplicate", url.Values{}).Status
			},
		},
		"delete": {
			expect: func(m *mocks.MockThemes) { m.EXPECT().Remove(mock.Anything, mock.Anything, "t1").Return(gone) },
			send:   func(h *pagetest.Harness) int { return h.Post(t, "/settings/themes/t1/delete", url.Values{}).Status },
		},
		"save": {
			expect: func(m *mocks.MockThemes) {
				added := validEntry()
				m.EXPECT().Entry(mock.Anything, "t1").Return(added, nil)
				m.EXPECT().Change(mock.Anything, mock.Anything, mock.Anything).Return(gone)
			},
			send: func(h *pagetest.Harness) int {
				return h.Post(t, "/settings/themes/t1", url.Values{"name": {"Night"}, "kind": {"dark"}}).Status
			},
		},
	} {
		page := pagetest.New(t, auth.RoleAdmin)
		themes := mocks.NewMockThemes(t)
		test.expect(themes)
		New(Deps{
			Frame: page.Frame, Access: nil, Defaults: nil, Backups: nil, Live: page.Hub, Plan: Plan{},
			Notifications: nil, Themes: themes,
		}).Register(page.Router())

		assert.Equal(t, http.StatusInternalServerError, test.send(page), name)
	}
}

// TestFileName covers naming an exported file. Anything but letters and
// digits becomes one dash. A name with neither is "theme".
func TestFileName(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]string{
		"Ops Night": "ops-night", `Rosé Pine "Dawn"`: "ros-pine-dawn", "--Night--": "night", "日本": "theme",
	} {
		assert.Equal(t, want, fileName(name), name)
	}
}

// validEntry returns a theme an admin added.
//
// Returns:
//   - theme.Entry: the theme.
func validEntry() theme.Entry {
	dracula, _ := theme.BuiltinTheme("dracula")
	dracula.ID, dracula.Source = "t1", theme.Added

	return theme.Entry{Resolved: dracula.Resolve(), Theme: dracula, Hash: "h", CSS: nil}
}

// themeUpload builds a request that uploads a theme file.
//
// Parameters:
//   - t: the test.
//   - name: the file's name.
//   - data: the file, or nil for a form without one.
//
// Returns:
//   - *http.Request: the request.
func themeUpload(t *testing.T, name string, data []byte) *http.Request {
	t.Helper()

	var body bytes.Buffer

	writer := multipart.NewWriter(&body)

	if data != nil {
		part, err := writer.CreateFormFile("file", name)
		require.NoError(t, err)

		_, err = part.Write(data)
		require.NoError(t, err)
	}

	require.NoError(t, writer.Close())

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/settings/themes/import", &body)
	request.Header.Set(fiber.HeaderContentType, writer.FormDataContentType())

	return request
}

// TestImportTheme covers importing a theme file. The dialog first asks for a
// file. A file gpsu reads is shown with its format and what gpsu raised. The
// admin may rename it before importing it. The import opens in the editor. A
// name another theme has and a file gpsu cannot read are explained.
func TestImportTheme(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)

	reply := h.page.Get(t, "/settings/themes?import=1")
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, `action="/settings/themes/import" enctype="multipart/form-data"`)
	assert.Contains(t, reply.Body, ".itermcolors")

	scheme := `{"name": "Paper Night", "background": "#1A1A1A", "foreground": "#DDDDDD", "blue": "#3355AA",
		"red": "#CC3333", "green": "#33AA33"}`

	reply = h.page.Send(t, themeUpload(t, "paper.json", []byte(scheme)))
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		`action="/settings/themes/import/confirm"`, `value="Paper Night"`, `name="kind" value="dark" checked`,
		"gpsu read the file in the Windows Terminal format.", "It raised", "accent", `name="document"`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	document := regexp.MustCompile(`name="document" value="([^"]*)"`).FindStringSubmatch(reply.Body)
	require.Len(t, document, 2)

	sent := url.Values{"document": {html.UnescapeString(document[1])}, "name": {"Paper"}, "kind": {"dark"}}

	reply = h.page.Post(t, "/settings/themes/import/confirm", sent)
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.True(t, strings.HasSuffix(reply.Header.Get("Location"), "?done=imported"))

	reply = h.page.Get(t, reply.Header.Get("Location"))
	assert.Contains(t, reply.Body, "Theme imported. Check its colors below.")
	assert.Contains(t, reply.Body, `value="Paper"`)

	reply = h.page.Get(t, "/settings/themes")
	assert.Contains(t, reply.Body, "Imported")

	reply = h.page.Post(t, "/settings/themes/import/confirm", sent)
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was imported. Another theme has that name.")
	assert.Contains(t, reply.Body, `action="/settings/themes/import/confirm"`, "the dialog stays open")

	sent.Set("kind", "dim")
	reply = h.page.Post(t, "/settings/themes/import/confirm", sent)
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was imported. The kind must be light or dark.")

	reply = h.page.Post(t, "/settings/themes/import/confirm", url.Values{"document": {"{"}})
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was imported. Read the file again.")

	reply = h.page.Send(t, themeUpload(t, "x.json", []byte(`{"hello": 1}`)))
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "That file cannot be read. The file is JSON but not a theme gpsu knows.")

	reply = h.page.Send(t, themeUpload(t, "", nil))
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Choose a theme file.")
}

// TestImportThemeFails covers an import the store refuses. It is an error.
func TestImportThemeFails(t *testing.T) {
	t.Parallel()

	page := pagetest.New(t, auth.RoleAdmin)
	themes := mocks.NewMockThemes(t)
	themes.EXPECT().Add(mock.Anything, mock.Anything, mock.Anything).Return("", errors.New("database gone"))
	New(Deps{
		Frame: page.Frame, Access: nil, Defaults: nil, Backups: nil, Live: page.Hub, Plan: Plan{},
		Notifications: nil, Themes: themes,
	}).Register(page.Router())

	dracula, _ := theme.BuiltinTheme("dracula")
	reply := page.Post(t, "/settings/themes/import/confirm", url.Values{
		"document": {string(theme.Encode(&dracula))}, "name": {"Night"}, "kind": {"dark"},
	})
	assert.Equal(t, http.StatusInternalServerError, reply.Status)
}
