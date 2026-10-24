// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// testEdit returns a dashboard of two widgets being edited.
//
// Returns:
//   - Edit: the page.
func testEdit() Edit {
	return Edit{
		Action: "/dashboards/d1/edit", Cancel: "/dashboards/d1", Draft: `{"name":"Mine"}`, Name: "Mine",
		CSRFToken: "token", CanShare: false,
		Cards: []Card{
			{
				Widget: Widget{ID: "w1", Title: "Inlet", Server: "r730xd", Width: 6, Empty: "No readings yet."},
				Width:  "6", Height: "m", First: true,
			},
			{
				Widget: Widget{ID: "w2", Title: "Fans", Server: "r730xd", Width: 12, Empty: "No readings yet."},
				Width:  "12", Height: "l", Last: true,
			},
		},
	}
}

// TestEditPage covers a dashboard being edited. The form carries the draft.
// Each card has its controls. The first and last cannot move further.
// Sharing is off for a role that may not share.
func TestEditPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, EditPage(testEdit()))

	for _, part := range []string{
		`action="/dashboards/d1/edit"`, `name="draft" value="{&#34;name&#34;:&#34;Mine&#34;}"`, `name="name" value="Mine"`,
		`href="/dashboards/d1"`, `value="save"`, `value="reset"`, `value="delete"`, `value="add"`,
		`value="left:w1" disabled`, `value="right:w2" disabled`, `value="remove:w1"`, `value="edit:w2"`,
		`<option value="6" selected>Width ½</option>`, `<option value="l" selected>Height L</option>`,
		`value="true" disabled`, "Save the dashboard to keep them.",
	} {
		assert.Contains(t, html, part)
	}

	assert.Equal(t, 1, strings.Count(html, `value="left:w2"`))
	assert.NotContains(t, html, "alertdialog")
}

// TestEditPageStates covers an error, the delete confirmation, and the
// widget editor. Each shows only when asked for.
func TestEditPageStates(t *testing.T) {
	t.Parallel()

	edit := testEdit()
	edit.Error, edit.ConfirmDelete, edit.CanShare, edit.Shared = "Nothing was saved.", true, true, true
	edit.Editor = &Editor{ID: "w9", Type: "chart", New: true}

	html := uitest.Render(t, EditPage(edit))
	assert.Contains(t, html, `role="alert"`)
	assert.Contains(t, html, "Delete Mine and its widgets?")
	assert.Contains(t, html, `value="delete-confirm"`)
	assert.Contains(t, html, `value="true" checked`)
	assert.Contains(t, html, "Add widget")
}
