// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import "github.com/nicholas-fedor/gpsu/internal/web/ui/chart"

// DashboardPage is the Overview: the dashboards a user may see, and one of
// them drawn.
type DashboardPage struct {
	// Name is the drawn dashboard's name.
	Name string

	// SharedBy names the owner of a shared dashboard the user may not
	// change, or is "".
	SharedBy string

	// Tabs are the dashboards the user may see.
	Tabs []DashboardTab

	// Widgets are the drawn dashboard's widgets.
	Widgets []WidgetView

	// Hidden counts the widgets the user's role may not see.
	Hidden int
}

// DashboardTab is one dashboard in the tabs.
type DashboardTab struct {
	// ID identifies it.
	ID string

	// Name is its name.
	Name string

	// Active marks the drawn dashboard.
	Active bool

	// Shared marks a dashboard others see.
	Shared bool
}

// WidgetView is one widget, ready to draw.
type WidgetView struct {
	// Chart is a chart widget's chart, or nil.
	Chart *chart.Chart

	// Value is a value widget's value, or nil.
	Value *ValueView

	// Control is a fan control or server widget's state, or nil.
	Control *ControlView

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
	Events []EventView

	// Width is how many of twelve columns it spans.
	Width int
}

// spans are the classes of each widget width, spelled out in full so
// Tailwind finds them. A widget spans the whole row on a phone and half of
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
//   - width: the width, in columns of twelve.
//
// Returns:
//   - string: the classes, the whole row's for an unknown width.
func spanClass(width int) string {
	if class, ok := spans[width]; ok {
		return class
	}

	return spans[12]
}
