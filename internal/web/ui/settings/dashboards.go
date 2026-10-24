// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

// Dashboards is the Dashboards settings page.
type Dashboards struct {
	// Notice confirms a change, or is "".
	Notice string

	// Error explains a change that failed, or is "".
	Error string

	// CSRFToken is the session's token. Every form sends it.
	CSRFToken string

	// Start is the chosen start page's ID.
	Start string

	// Tabs are the Settings pages' tabs.
	Tabs []Tab

	// BuiltIns are the built-in dashboards in tab order.
	BuiltIns []Offer

	// Starts are the dashboards everyone may start on.
	Starts []Option
}

// Offer is a built-in dashboard an admin offers or hides.
type Offer struct {
	// ID identifies it.
	ID string

	// Name names it.
	Name string

	// Offered reports that everyone is offered it.
	Offered bool
}
