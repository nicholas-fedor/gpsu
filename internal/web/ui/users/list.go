// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

// List is the Users page.
type List struct {
	// Add is the dialog that adds a local account, or nil.
	Add *AddForm

	// Link is a new account's setup link, shown once, or nil.
	Link *SetupLink

	// Query is the search, or "".
	Query string

	// CSRFToken is the session's token. Every form sends it.
	CSRFToken string

	// Filters are the tabs that narrow the list by role or status.
	Filters []Filter

	// Rows are the users shown.
	Rows []Row

	// CanAdd reports that admins may add local accounts here.
	CanAdd bool
}

// AddForm is the dialog that adds a local account.
type AddForm struct {
	// Username is the username typed, or "".
	Username string

	// Name is the display name typed, or "".
	Name string

	// Role is the role chosen: "viewer", "operator", or "admin".
	Role string

	// Error explains a refused account, or is "".
	Error string
}

// SetupLink is a setup link shown once to the admin who made it.
type SetupLink struct {
	// URL is the link.
	URL string

	// Username names the account.
	Username string

	// Name is the account's display name.
	Name string

	// Role names the account's role.
	Role string

	// Expires says when the link stops working.
	Expires string

	// Done is where the dialog's Done button leads.
	Done string
}

// Filter is one tab of the list.
type Filter struct {
	// Href links to the list with this filter.
	Href string

	// Label names it with its count. An example is "Admins 1".
	Label string

	// Active marks the filter shown.
	Active bool
}

// Row is one user in the list.
type Row struct {
	// Href links to the user's page.
	Href string

	// Initials stand in for a picture.
	Initials string

	// Name is the user's name.
	Name string

	// Email is their email address, or "".
	Email string

	// Role names their role, or "No role". An example is "Operator".
	Role string

	// RoleNote says where the role comes from.
	RoleNote string

	// Status says whether they may sign in. An example is "Active".
	Status string

	// LastSeen says when they were last seen.
	LastSeen string

	// RoleTone is how the role's badge reads.
	RoleTone ui.Tone

	// StatusTone is how the status reads.
	StatusTone ui.Tone

	// Owner reports the user who owns gpsu.
	Owner bool

	// Logins counts their active logins.
	Logins int

	// Tokens counts their API tokens.
	Tokens int
}
