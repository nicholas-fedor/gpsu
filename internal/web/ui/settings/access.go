// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

// Access is the Access settings page.
type Access struct {
	// Notice confirms a change, or is "".
	Notice string

	// Error explains a change that failed, or is "".
	Error string

	// CSRFToken is the session's token, sent with every form.
	CSRFToken string

	// Tabs are the Settings pages' tabs.
	Tabs []Tab

	// Groups are the capabilities, in groups.
	Groups []Group

	// Limits are the limits on non-admins.
	Limits []Limit

	// Changed reports that an admin changed the defaults.
	Changed bool
}

// Group is a group of rows of the access table.
type Group struct {
	// Label names it.
	Label string

	// Rows are its rows.
	Rows []Row
}

// Row is one capability of each role.
type Row struct {
	// ID identifies it within the page.
	ID string

	// Label names the capability.
	Label string

	// Tip says more about it, or is "".
	Tip string

	// Viewer is the viewer's cell.
	Viewer Cell

	// Operator is the operator's cell.
	Operator Cell
}

// Cell is one role's setting of one capability.
type Cell struct {
	// Kind is how the cell shows.
	Kind CellKind

	// Name is the form field it sends.
	Name string

	// Value is the chosen value of a select.
	Value string

	// Text is a fixed cell's text.
	Text string

	// Options are a select's choices.
	Options []Option

	// On reports a switch that is on.
	On bool
}

// Limit is one limit on non-admins.
type Limit struct {
	// Name is the form field it sends.
	Name string

	// Label names it.
	Label string

	// Value is its value.
	Value int

	// Max is the most it may be.
	Max int
}

// CellKind is how a cell shows.
type CellKind string

// Kinds of cells.
const (
	// CellSwitch is a switch an admin turns on or off.
	CellSwitch CellKind = "switch"

	// CellSelect is a select an admin chooses from.
	CellSelect CellKind = "select"

	// CellFixed is text the role decides.
	CellFixed CellKind = "fixed"
)
