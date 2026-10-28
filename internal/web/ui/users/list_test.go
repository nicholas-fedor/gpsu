// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestListPage covers the Users page. The search keeps its query. The
// active filter is marked. Each row shows a user's role and status and links
// to their page. An empty list says nothing matches.
func TestListPage(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, ListPage(List{
		Controls: ui.ListControls{
			Path: "/users", Query: "kim", Chosen: "operator", Search: "Search users", Placeholder: "Search by name or email",
			Narrow: "Filter users", Filters: []ui.Filter{{Key: "", Label: "All", Count: 2}, {Key: "operator", Label: "Operators", Count: 1}},
		},
		Rows: []Row{{
			Href: "/users/alex", Initials: "AK", Name: "Alex Kim", Email: "alex@example.com", Role: "Operator",
			RoleNote: "from groups", Status: "Active", LastSeen: "10-21 08:40", RoleTone: ui.ToneInfo,
			StatusTone: ui.ToneNormal, Logins: 2, Tokens: 1,
		}},
	}))

	for _, part := range []string{
		`name="q" value="kim"`, `href="/users?filter=operator&amp;q=kim"`, ">AK<",
		"alex@example.com", "from groups", `href="/users/alex"`, ">Manage<",
	} {
		assert.Contains(t, html, part)
	}

	assert.Regexp(t, uitest.ShownTab("Operators", 1), html)
	assert.Contains(t, uitest.Render(t, ListPage(List{})), "No users match.")
}
