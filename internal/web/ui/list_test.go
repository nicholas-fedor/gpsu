// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestListControlsHref covers each tab's link. It keeps the search. The tab
// for every item sends no filter, and no search and no filter leave the bare
// path.
func TestListControlsHref(t *testing.T) {
	t.Parallel()

	controls := ListControls{Path: "/servers", Query: "r7 lab"}

	assert.Equal(t, "/servers?filter=stopped&q=r7+lab", controls.Href("stopped"))
	assert.Equal(t, "/servers?q=r7+lab", controls.Href(""))

	controls.Query = ""
	assert.Equal(t, "/servers", controls.Href(""))
}

// TestListToolbar covers the toolbar. The search keeps the tab shown in a
// hidden field. The tab shown is marked. Without a tab, the search sends no
// filter.
func TestListToolbar(t *testing.T) {
	t.Parallel()

	controls := ListControls{
		Path: "/servers", Query: "lab", Chosen: "stopped", Search: "Search servers", Placeholder: "Search by name",
		Narrow: "Filter servers", Filters: []Filter{{Key: "", Label: "All", Count: 3}, {Key: "stopped", Label: "Stopped", Count: 1}},
	}

	html := uitest.Render(t, ListToolbar(controls))

	for _, part := range []string{
		`action="/servers"`, `name="filter" value="stopped"`, `name="q" value="lab"`, `placeholder="Search by name"`,
		`aria-label="Search servers"`, `aria-label="Filter servers"`, `href="/servers?q=lab"`,
		`href="/servers?filter=stopped&amp;q=lab"`,
	} {
		assert.Contains(t, html, part)
	}

	assert.Regexp(t, uitest.ShownTab("Stopped", 1), html)
	assert.Regexp(t, uitest.Tab("All", 3), html)

	controls.Chosen = ""
	assert.NotContains(t, uitest.Render(t, ListToolbar(controls)), `name="filter"`)
}

// TestTabs covers counting and choosing tabs. Each tab counts the items it
// shows. The chosen tab shows its items. A key no tab has shows every item.
func TestTabs(t *testing.T) {
	t.Parallel()

	tabs := []Tab[int]{
		{Key: "", Label: "All", Match: func(int) bool { return true }},
		{Key: "even", Label: "Even", Match: func(n int) bool { return n%2 == 0 }},
	}

	assert.Equal(t, []Filter{{Key: "", Label: "All", Count: 3}, {Key: "even", Label: "Even", Count: 1}},
		Tabs(tabs, []int{1, 2, 3}))
	assert.True(t, Shows(tabs, "even", 2))
	assert.False(t, Shows(tabs, "even", 3))
	assert.True(t, Shows(tabs, "unknown", 3))
}
