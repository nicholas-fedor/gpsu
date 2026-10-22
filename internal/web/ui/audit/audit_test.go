// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package audit

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// testView returns a page of two events with the first selected.
//
// Returns:
//   - View: the page.
func testView() View {
	return View{
		Selected: &Detail{
			Action: "user-changed", Time: "2026-10-21 13:05:12 MST", ID: "18342", By: "Nick Fedor", Actor: "nick",
			Server: "–", Detail: "sam: role viewer", Link: "/audit?event=18342", Tone: ui.ToneNormal,
		},
		Filters: Filters{
			Search: "role", Action: "user-changed", Actors: []Option{{Value: "nick", Label: "Nick Fedor"}},
			Actions: []Option{{Value: "user-changed", Label: "user-changed"}}, Servers: []Option{{Value: "r720", Label: "r720"}},
		},
		Older: "/audit?before=18341", ExportCSV: "/audit/export?format=csv", ExportJSON: "/audit/export?format=json",
		Showing: "Showing 2 of 214 events",
		Rows: []Row{
			{Href: "/audit?event=18342", Time: "10-21 13:05", Action: "user-changed", Server: "–", By: "Nick Fedor", Selected: true},
			{Href: "/audit?event=18341", Time: "10-21 12:40", Action: "handoff", Server: "r720", By: "gpsu", Tone: ui.ToneWarn},
		},
	}
}

// TestPage covers the Audit log page. The filters keep what was sent. The
// selected event is marked and its details show. Paging links show only
// when there is a page to go to.
func TestPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, Page(testView()))

	for _, part := range []string{
		`name="q" value="role"`, `<option value="user-changed" selected>`, `<option value="">Anyone</option>`,
		`href="/audit/export?format=csv"`, `href="/audit/export?format=json"`, `aria-current="true"`,
		"bg-accent-soft", "event 18342", "Recorded as", "sam: role viewer", "Link to this event",
		"Showing 2 of 214 events", `href="/audit?before=18341"`, `aria-disabled="true">Newer`,
	} {
		assert.Contains(t, html, part)
	}
}

// TestPageEmpty covers a page with no events and none selected.
func TestPageEmpty(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, Page(View{Showing: "Showing 0 of 0 events"}))
	assert.Contains(t, html, "No events match.")
	assert.NotContains(t, html, "event-title")
}
