// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

// Defaults is the Defaults settings page.
type Defaults struct {
	// Notice confirms a change, or is "".
	Notice string

	// Error explains a change that failed, or is "".
	Error string

	// CSRFToken is the session's token. Every form sends it.
	CSRFToken string

	// Tabs are the Settings pages' tabs.
	Tabs []Tab

	// Cards are the groups of defaults.
	Cards []Card

	// Changed reports that an admin changed the built-in defaults.
	Changed bool
}

// Card is one group of defaults such as those of the overrides.
type Card struct {
	// ID identifies it within the page.
	ID string

	// Title names it.
	Title string

	// Picks are its sets of choices to offer.
	Picks []Pick

	// Fields are its single choices.
	Fields []Field
}

// Pick is a set of choices a form offers. Each one is turned on or off.
type Pick struct {
	// Name is the form field.
	Name string

	// Label names it.
	Label string

	// Choices are the choices.
	Choices []Choice
}

// Choice is one choice of a [Pick].
type Choice struct {
	// Value is the form value.
	Value string

	// Label names it.
	Label string

	// Chosen reports that it is offered.
	Chosen bool
}

// Field is one choice made from a list.
type Field struct {
	// Name is the form field.
	Name string

	// Label names it.
	Label string

	// Tip says more about it, or is "".
	Tip string

	// Value is the current choice.
	Value string

	// Options are what it may be.
	Options []Option
}
