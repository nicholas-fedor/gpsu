// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboards

import (
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Layout is a dashboard's widgets in reading order.
type Layout struct {
	// Widgets are the widgets.
	Widgets []Widget `json:"widgets"`
}

// Widget is one tile of a dashboard.
type Widget struct {
	// ID tells the widget apart within its dashboard.
	ID string `json:"id"`

	// Type is what the widget shows.
	Type WidgetType `json:"type"`

	// Title is the widget's title, or "" for one made from its content.
	Title string `json:"title,omitempty"`

	// Server is the server it shows.
	Server string `json:"server"`

	// Height is how tall it is.
	Height Height `json:"height"`

	// Range is the time it covers.
	Range access.Range `json:"range,omitempty"`

	// Series are a chart's or a value's series.
	Series []SeriesRef `json:"series,omitempty"`

	// Width is how many of twelve columns it spans.
	Width int `json:"width"`

	// Options are a chart's options.
	Options Options `json:"options"`
}

// SeriesRef names a series on the widget's server by its metric and key.
type SeriesRef struct {
	// Metric is what the series measures.
	Metric store.Metric `json:"metric"`

	// Key tells apart a metric's series, or is "".
	Key string `json:"key"`
}

// Options change how a chart draws.
type Options struct {
	// HandoffLines draws the server's hand-off temperatures.
	HandoffLines bool `json:"handoffLines"`

	// ShadeIDRAC shades the time the iDRAC controlled the fans.
	ShadeIDRAC bool `json:"shadeIdrac"`

	// ShadeAnticipation shades load anticipation expected. It tells apart the
	// load it ramped the fans for.
	ShadeAnticipation bool `json:"shadeAnticipation"`

	// Band draws each series' minimum and maximum around its average.
	Band bool `json:"band"`
}

// WidgetType is what a widget shows.
type WidgetType string

// Height is how tall a widget is.
type Height string

// Widget types.
const (
	// WidgetChart draws series over time.
	WidgetChart WidgetType = "chart"

	// WidgetValue shows one series' latest value and a sparkline.
	WidgetValue WidgetType = "value"

	// WidgetControl shows who controls a server's fans.
	WidgetControl WidgetType = "control"

	// WidgetEvents lists a server's hand-offs and overrides.
	WidgetEvents WidgetType = "events"

	// WidgetServer is a server's summary card.
	WidgetServer WidgetType = "server"
)

// Heights.
const (
	// HeightSmall is a short widget.
	HeightSmall Height = "s"

	// HeightMedium is a widget of the usual height.
	HeightMedium Height = "m"

	// HeightLarge is a tall widget.
	HeightLarge Height = "l"
)

// Bounds of a layout.
const (
	// maxTitle is the longest widget title in characters.
	maxTitle = 80

	// maxID is the longest widget ID in characters.
	maxID = 32
)

// Widths are in columns of twelve.
const (
	// WidthQuarter spans a quarter of the row.
	WidthQuarter = 3

	// WidthThird spans a third of the row.
	WidthThird = 4

	// WidthHalf spans half the row.
	WidthHalf = 6

	// WidthTwoThirds spans two thirds of the row.
	WidthTwoThirds = 8

	// WidthFull spans the whole row.
	WidthFull = 12
)

// widths are the widths a widget may have.
var widths = []int{WidthQuarter, WidthThird, WidthHalf, WidthTwoThirds, WidthFull}

// Default returns the layout a new dashboard starts from. It draws the last
// 24 hours.
//
// Parameters:
//   - servers: the servers' names.
//
// Returns:
//   - Layout: the layout.
func Default(servers []string) Layout {
	return DefaultOver(servers, access.RangeDay)
}

// DefaultOver returns the built-in layout over a range. For a single server,
// it shows a chart and the latest values. It also shows that server's fan
// control and events. For more servers, it shows a card per server and the
// first server's events.
//
// Parameters:
//   - servers: the servers' names.
//   - span: the range the charts, cards, and events cover.
//
// Returns:
//   - Layout: the layout.
func DefaultOver(servers []string, span access.Range) Layout {
	layout := Layout{Widgets: []Widget{}}
	if len(servers) == 0 {
		return layout
	}

	add := func(widget Widget) {
		widget.ID = fmt.Sprintf("w%d", len(layout.Widgets)+1)
		layout.Widgets = append(layout.Widgets, widget)
	}

	if len(servers) > 1 {
		for _, server := range servers {
			add(widget(WidgetServer, server, WidthHalf, span))
		}

		add(widget(WidgetEvents, servers[0], WidthFull, span))

		return layout
	}

	server := servers[0]
	overview := widget(WidgetChart, server, WidthFull, span)

	overview.Height = HeightLarge
	overview.Series = []SeriesRef{
		{Metric: store.MetricControlTemperature, Key: ""},
		{Metric: store.MetricCPUMax, Key: ""},
		{Metric: store.MetricFanCommand, Key: ""},
		{Metric: store.MetricPower, Key: ""},
	}
	overview.Options = Options{HandoffLines: true, ShadeIDRAC: true, ShadeAnticipation: true, Band: false}
	add(overview)

	for _, metric := range []store.Metric{store.MetricControlTemperature, store.MetricFanCommand, store.MetricPower} {
		value := widget(WidgetValue, server, WidthQuarter, access.RangeHour)

		value.Series = []SeriesRef{{Metric: metric, Key: ""}}
		add(value)
	}

	add(widget(WidgetControl, server, WidthQuarter, ""))
	add(widget(WidgetEvents, server, WidthFull, span))

	return layout
}

// widget returns a widget of a type with the usual height and no series.
//
// Parameters:
//   - kind: the type.
//   - server: the server.
//   - width: the width.
//   - span: the time range.
//
// Returns:
//   - Widget: the widget.
func widget(kind WidgetType, server string, width int, span access.Range) Widget {
	return Widget{
		ID: "", Type: kind, Title: "", Server: server, Height: HeightMedium, Range: span, Series: nil, Width: width,
		Options: Options{HandoffLines: false, ShadeIDRAC: false, ShadeAnticipation: false, Band: false},
	}
}

// validate reports a layout that cannot be shown.
//
// Parameters:
//   - servers: the servers gpsu controls.
//   - maxWidgets: the most widgets allowed.
//   - maxSeries: the most series a chart may draw.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (l *Layout) validate(servers []string, maxWidgets, maxSeries int) error {
	if len(l.Widgets) > maxWidgets {
		return refusal.Newf(ErrInvalid, "at most %d widgets", maxWidgets)
	}

	ids := make(map[string]bool, len(l.Widgets))

	for i := range l.Widgets {
		widget := &l.Widgets[i]

		err := widget.validate(servers, maxSeries)
		if err != nil {
			return fmt.Errorf("widget %d: %w", i+1, err)
		}

		if ids[widget.ID] {
			return refusal.Newf(ErrInvalid, "widget %d repeats the ID %q", i+1, widget.ID)
		}

		ids[widget.ID] = true
	}

	return nil
}

// validText reports an ID and title of allowed lengths.
//
// Returns:
//   - bool: true when the ID has 1 to maxID characters and the title at most
//     maxTitle.
func (w *Widget) validText() bool {
	id := utf8.RuneCountInString(w.ID)

	return id >= 1 && id <= maxID && utf8.RuneCountInString(w.Title) <= maxTitle
}

// validate reports a widget that cannot be shown.
//
// Parameters:
//   - servers: the servers gpsu controls.
//   - maxSeries: the most series a chart may draw.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (w *Widget) validate(servers []string, maxSeries int) error {
	switch {
	case !w.validText():
		return refusal.Newf(ErrInvalid, "an ID must have 1 to %d characters, and a title at most %d", maxID,
			maxTitle)
	case !slices.Contains(servers, w.Server):
		return refusal.Newf(ErrInvalid, "unknown server %q", w.Server)
	case !slices.Contains(widths, w.Width):
		return refusal.Newf(ErrInvalid, "the width must be one of %v", widths)
	case w.Height != HeightSmall && w.Height != HeightMedium && w.Height != HeightLarge:
		return refusal.Newf(ErrInvalid, "the height must be s, m, or l")
	case w.Range != "" && !w.Range.Valid():
		return refusal.Newf(ErrInvalid, "unknown range %q", w.Range)
	default:
		return w.validateSeries(maxSeries)
	}
}

// validateSeries reports series a widget cannot show. A chart needs 1 to
// maxSeries. A value needs exactly one. Other widgets take none.
//
// Parameters:
//   - maxSeries: the most series a chart may draw.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (w *Widget) validateSeries(maxSeries int) error {
	least, most := 0, 0

	switch w.Type {
	case WidgetChart:
		least, most = 1, maxSeries
	case WidgetValue:
		least, most = 1, 1
	case WidgetControl, WidgetEvents, WidgetServer:
	default:
		return refusal.Newf(ErrInvalid, "unknown widget type %q", w.Type)
	}

	if len(w.Series) < least || len(w.Series) > most {
		return refusal.Newf(ErrInvalid, "a %s widget takes %d to %d series", w.Type, least, most)
	}

	for _, ref := range w.Series {
		if !charts.Known(ref.Metric) {
			return refusal.Newf(ErrInvalid, "unknown metric %q", ref.Metric)
		}
	}

	return nil
}
