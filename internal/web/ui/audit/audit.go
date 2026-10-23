// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package audit

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

// View is the Audit log page.
type View struct {
	// Selected is the event whose details show, or nil.
	Selected *Detail

	// Filters is the filter form.
	Filters Filters

	// Newer links to the page of newer events, or is "".
	Newer string

	// Older links to the page of older events, or is "".
	Older string

	// ExportCSV links to the filtered events as CSV.
	ExportCSV string

	// ExportJSON links to them as JSON.
	ExportJSON string

	// Showing says how many events show of how many match.
	Showing string

	// Rows are the events shown from newest to oldest.
	Rows []Row
}

// Filters is the filter form. It holds what it was sent.
type Filters struct {
	// Search is text the detail holds.
	Search string

	// Action is the action picked, or "".
	Action string

	// Server is the server picked, or "".
	Server string

	// Actor is who was picked, or "".
	Actor string

	// From is the first day as YYYY-MM-DD, or "".
	From string

	// To is the last day as YYYY-MM-DD, or "".
	To string

	// Actions are the actions to pick from.
	Actions []Option

	// Servers are the servers to pick from.
	Servers []Option

	// Actors are who to pick from.
	Actors []Option
}

// Option is one choice of a select.
type Option struct {
	// Value is what the form sends.
	Value string

	// Label is what the admin sees.
	Label string
}

// Row is one event in the list.
type Row struct {
	// Href links to the list with this event's details.
	Href string

	// Time is when it happened.
	Time string

	// Action is what happened.
	Action string

	// Server is the server it concerns, or "–".
	Server string

	// Detail adds context.
	Detail string

	// By names who did it.
	By string

	// Tone is how the action's badge reads.
	Tone ui.Tone

	// Selected marks the event whose details show.
	Selected bool
}

// Detail is one event's details.
type Detail struct {
	// Action is what happened.
	Action string

	// Time is the full date and time it happened.
	Time string

	// ID identifies the event.
	ID string

	// By names who did it.
	By string

	// Actor is who did it as the log records them.
	Actor string

	// Server is the server it concerns, or "–".
	Server string

	// Detail adds context.
	Detail string

	// Link is the event's own address.
	Link string

	// Tone is how the action's badge reads.
	Tone ui.Tone
}
