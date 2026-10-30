// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

// Editor edits one widget of a dashboard being edited.
type Editor struct {
	// ID identifies the widget.
	ID string

	// Type is the widget's kind. An example is "chart".
	Type string

	// Title is its title, or "" for one from what it shows.
	Title string

	// Server is the server it shows.
	Server string

	// Range is how far back it reads.
	Range string

	// Servers are the servers to choose from.
	Servers []Choice

	// Ranges are the ranges the user's role may chart.
	Ranges []Choice

	// Groups are the server's series to choose from. They group by category.
	Groups []MetricGroup

	// HandoffLines draws the hand-off temperatures on a chart.
	HandoffLines bool

	// ShadeIDRAC shades a chart while the iDRAC controls the fans.
	ShadeIDRAC bool

	// ShadeAnticipation shades the load anticipation expected on a chart.
	ShadeAnticipation bool

	// Band draws a chart's minimum to maximum as a band.
	Band bool

	// New reports a widget not yet on the dashboard.
	New bool
}

// MetricGroup is the series of one category.
type MetricGroup struct {
	// Label names the category.
	Label string

	// Metrics are its series.
	Metrics []Metric
}

// Metric is one series to choose.
type Metric struct {
	// Value is what the form sends.
	Value string

	// Label names the series.
	Label string

	// Chosen marks a series the widget shows.
	Chosen bool
}

// Choice is one choice of a select or a set of radio buttons.
type Choice struct {
	// Value is what the form sends.
	Value string

	// Label is what the user sees.
	Label string
}
