// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

// Tab is one tab of the Settings pages.
type Tab struct {
	// Label names it.
	Label string

	// Href links to it.
	Href string

	// About says what the page is for. The header shows the active tab's.
	About string

	// Active marks the tab shown.
	Active bool
}

// Option is one choice of a select.
type Option struct {
	// Value is what the form sends.
	Value string

	// Label is what the admin sees.
	Label string
}
