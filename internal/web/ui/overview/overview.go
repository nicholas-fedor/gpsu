// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
)

// View is the Overview. It holds the dashboards a user may see. One of
// them is drawn.
type View struct {
	// Name is the drawn dashboard's name.
	Name string

	// SharedBy names the owner of a shared dashboard the user may not
	// change, or is "".
	SharedBy string

	// EditHref links to editing the drawn dashboard, or is "" when the user
	// may not change it.
	EditHref string

	// CSRFToken is the session's token. Every form sends it.
	CSRFToken string

	// DuplicateHref links to editing a copy of the drawn dashboard, or is ""
	// when the user may not build one.
	DuplicateHref string

	// ManageHref links to where an admin chooses the built-in dashboards
	// everyone may open, or is "".
	ManageHref string

	// Fleet is who controls each server's fans.
	Fleet Fleet

	// Tabs are the dashboards the user may see.
	Tabs []Tab

	// Widgets are the drawn dashboard's widgets.
	Widgets []Widget

	// Hidden counts the widgets the user's role may not see.
	Hidden int

	// CanCreate reports that the user may build a dashboard of their own.
	CanCreate bool
}

// Tab is one dashboard in the tabs.
type Tab struct {
	// ID identifies it.
	ID string

	// Name is its name.
	Name string

	// Active marks the drawn dashboard.
	Active bool

	// Shared marks a dashboard a user shared with others.
	Shared bool
}

// Widget is one widget that is ready to draw.
type Widget struct {
	// Chart is a chart widget's chart, or nil.
	Chart *chart.Chart

	// Value is a value widget's value, or nil.
	Value *Value

	// Control is a fan control or server widget's state, or nil.
	Control *ui.ControlView

	// ID identifies it within its dashboard.
	ID string

	// Title is its title.
	Title string

	// Server is the server it shows.
	Server string

	// Notice says the role cut its range, or is "".
	Notice string

	// Empty says why it shows nothing, or is "".
	Empty string

	// Height is its height: "s", "m", or "l".
	Height string

	// Events are an events widget's events.
	Events []Event

	// Width is how many of twelve columns it spans.
	Width int
}

// Value is a value widget's latest value.
type Value struct {
	// Spark is its recent history drawn small. It is nil without one.
	Spark *chart.Chart

	// Text is the value.
	Text string

	// Meter is how full a percentage is, from 0 to 100. It is nil for any
	// other unit.
	Meter *float64

	// Unit is its unit.
	Unit string

	// Note says more about it, or is "". It gives the value's time when the
	// value is older than the page.
	Note string
}

// Event is one event of a server.
type Event struct {
	// Time is when it happened.
	Time string

	// Label names it. An example is "Override".
	Label string

	// Detail says more about it.
	Detail string

	// Tone is how it reads at a glance.
	Tone ui.Tone
}

// spans are the classes of each widget width. They are spelled out in full
// so Tailwind finds them. A widget spans the whole row on a phone and half of
// it on a tablet.
var spans = map[int]string{
	3:  "col-span-12 md:col-span-6 xl:col-span-3",
	4:  "col-span-12 md:col-span-6 xl:col-span-4",
	6:  "col-span-12 xl:col-span-6",
	8:  "col-span-12 xl:col-span-8",
	12: "col-span-12",
}

// spanClass returns the classes of a widget width.
//
// Parameters:
//   - width: the width in columns of twelve.
//
// Returns:
//   - string: the classes, or the whole row's for an unknown width.
func spanClass(width int) string {
	if class, ok := spans[width]; ok {
		return class
	}

	return spans[12]
}

// message returns the one short message a widget shows in place of its body.
// That is why it shows nothing, or that an events widget has no events.
//
// Returns:
//   - string: the message, or "" for a widget with a body to draw.
func (w *Widget) message() string {
	switch {
	case w.Empty != "":
		return w.Empty
	case w.Chart == nil && w.Value == nil && w.Control == nil && len(w.Events) == 0:
		return "No events in this time range."
	default:
		return ""
	}
}
