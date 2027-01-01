// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package widgets

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/overview"
)

// Charts reads the series a widget draws.
type Charts interface {
	// Catalog returns a server's series that a role may chart.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server's name.
	//   - policy: the caller's role's policy.
	//
	// Returns:
	//   - []charts.SeriesInfo: the series.
	//   - error: a failed query.
	Catalog(ctx context.Context, server string, policy access.Policy) ([]charts.SeriesInfo, error)

	// Read returns the readings of some series.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - policy: the caller's role's policy.
	//   - query: the series, range, and points.
	//
	// Returns:
	//   - charts.Result: the readings.
	//   - error: a failed query.
	Read(ctx context.Context, policy access.Policy, query charts.Query) (charts.Result, error)

	// Control returns how much of each point's time the iDRAC ran a server's
	// fans.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - policy: the caller's role's policy.
	//   - server: the server's name.
	//   - query: the range and points. Its series are ignored.
	//
	// Returns:
	//   - []store.ControlBucket: the points, oldest first.
	//   - error: a failed query.
	Control(ctx context.Context, policy access.Policy, server string, query charts.Query) ([]store.ControlBucket, error)
}

// Configs looks up each server's controller configuration.
type Configs interface {
	// Config returns a server's configuration.
	//
	// Parameters:
	//   - name: the server's name.
	//
	// Returns:
	//   - control.Config: the configuration.
	//   - bool: false for a server that isn't running.
	Config(name string) (control.Config, bool)
}

// Events reads the audit log for a server's events.
type Events interface {
	// Events returns the audit log's newest events.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - limit: the most events.
	//
	// Returns:
	//   - []store.Event: the events, newest first.
	//   - error: a failed query.
	Events(ctx context.Context, limit int) ([]store.Event, error)
}

// Deps are what widgets draw from.
type Deps struct {
	// Frame says who controls each server's fans.
	Frame *frame.Frame

	// Charts reads series and readings.
	Charts Charts

	// Configs reads each server's handoff temperatures.
	Configs Configs

	// Events reads the audit log.
	Events Events
}

// Builder turns a dashboard's widgets into what a page draws for one caller.
type Builder struct {
	// now is the current time.
	now time.Time

	// deps are what the widgets draw from.
	deps Deps

	// catalogs caches each server's series the caller may chart.
	catalogs map[string][]charts.SeriesInfo

	// location is the time zone of times shown.
	location *time.Location

	// policy is what the caller's role may do.
	policy access.Policy

	// preferences are the caller's preferences.
	preferences users.Preferences
}

// seriesStyle is how a series looks in a chart.
type seriesStyle struct {
	// label names it.
	label string

	// color is its line's color.
	color chart.Color

	// dashed draws its line dashed.
	dashed bool
}

// Widget sizes in SVG units.
const (
	// columnWidth is the width of one of twelve columns.
	columnWidth = 95

	// pointsPerColumn is how many points a chart gets per column it spans.
	pointsPerColumn = 25

	// mostShadedStep is the longest point that one reading can shade.
	mostShadedStep = 10 * time.Minute

	// halves splits a point's readings to find half of them.
	halves = 2

	// sparkWidth is a value widget's sparkline width.
	sparkWidth = 240

	// sparkHeight is its height.
	sparkHeight = 48

	// smallChart is the height of a small chart.
	smallChart = 140

	// mediumChart is the height of a chart of the usual height.
	mediumChart = 220

	// largeChart is the height of a tall chart.
	largeChart = 300
)

// fullPercent is a meter filled to the end.
const fullPercent = 100

// noReadings is what a widget without readings says.
const noReadings = "No readings yet."

// Events and conversions.
const (
	// maxEvents is the most events an events widget lists.
	maxEvents = 8

	// eventScan is how many audit events are scanned for a server's.
	eventScan = 500

	// hoursPerDay converts hours to days.
	hoursPerDay = 24

	// hoursNamedAsHours is the longest range named in hours.
	hoursNamedAsHours = 48
)

// chartHeights are a chart's heights by its widget's height.
var chartHeights = map[dashboards.Height]float64{
	dashboards.HeightSmall: smallChart, dashboards.HeightMedium: mediumChart, dashboards.HeightLarge: largeChart,
}

// metricStyles are how each metric looks in a chart.
var metricStyles = map[store.Metric]seriesStyle{
	store.MetricControlTemperature:   {"Control", chart.ColorText, false},
	store.MetricCPUMax:               {"CPU hottest", chart.ColorCPU1, false},
	store.MetricCPUAverage:           {"CPU average", chart.ColorCPU2, false},
	store.MetricCPUTemperature:       {"CPU", chart.ColorCPU1, false},
	store.MetricInletTemperature:     {"Inlet", chart.ColorInlet, false},
	store.MetricExhaustTemperature:   {"Exhaust", chart.ColorExhaust, false},
	store.MetricFanRPM:               {"Fan", chart.ColorFan, false},
	store.MetricFanCommand:           {"Fan speed", chart.ColorFan, true},
	store.MetricFanPolicy:            {"Policy target", chart.ColorFan, true},
	store.MetricFanTrial:             {"Trial target", chart.ColorSubtle, true},
	store.MetricAnticipation:         {"Anticipation", chart.ColorAccent, false},
	store.MetricAnticipationExpected: {"Expected ramp", chart.ColorAccent, true},
	store.MetricPower:                {"Power", chart.ColorPower, false},
	store.MetricReadDuration:         {"Read time", chart.ColorConnection, false},
}

// unitTexts are how each unit follows a value.
var unitTexts = map[charts.Unit]string{
	charts.UnitCelsius: "°C", charts.UnitPercent: "%", charts.UnitRPM: " rpm", charts.UnitWatts: " W",
	charts.UnitSeconds: " s",
}

// Label names a series as charts name it. An example is "CPU hottest".
//
// Parameters:
//   - info: the series.
//
// Returns:
//   - string: the name.
func Label(info *charts.SeriesInfo) string {
	return styleOf(info).label
}

// NewBuilder returns a builder for one caller.
//
// Parameters:
//   - deps: what the widgets draw from.
//   - policy: what the caller's role may do.
//   - preferences: the caller's preferences.
//   - now: the current time.
//
// Returns:
//   - *Builder: the builder.
func NewBuilder(deps Deps, policy access.Policy, preferences *users.Preferences, now time.Time) *Builder {
	return &Builder{
		now: now, deps: deps, catalogs: make(map[string][]charts.SeriesInfo),
		location: preferences.Location(), policy: policy, preferences: *preferences,
	}
}

// Build turns a widget into what a page draws.
//
// Parameters:
//   - ctx: the request's context.
//   - widget: the widget.
//
// Returns:
//   - overview.Widget: the widget, ready to draw.
//   - bool: false for a widget the caller's role may not see.
//   - error: a failed query.
func (b *Builder) Build(ctx context.Context, widget *dashboards.Widget) (overview.Widget, bool, error) {
	view := overview.Widget{
		Chart: nil, Value: nil, Control: nil, ID: widget.ID, Title: widget.Title, Server: widget.Server,
		Notice: "", Empty: "", Height: string(widget.Height), Events: nil, Width: widget.Width,
	}

	switch widget.Type {
	case dashboards.WidgetChart, dashboards.WidgetValue:
		return b.readings(ctx, widget, view)
	case dashboards.WidgetControl, dashboards.WidgetServer:
		fans := b.deps.Frame.Control(widget.Server).View(widget.Server)

		view.Control = &fans

		view.Title = titleOr(widget.Title, widget.Server)
		if widget.Type == dashboards.WidgetControl {
			view.Title = titleOr(widget.Title, "Fan control")
		}

		return view, true, nil
	case dashboards.WidgetEvents:
		if !b.policy.Can(access.ChartControl) {
			return view, false, nil
		}

		view.Title = titleOr(widget.Title, "Events")

		events, err := b.events(ctx, widget)

		view.Events = events

		return view, true, err
	default:
		return view, false, nil
	}
}

// Chart draws a chart widget for a page that shows the chart alone.
//
// Parameters:
//   - ctx: the request's context.
//   - widget: the widget.
//
// Returns:
//   - *chart.Chart: the chart, or nil when the caller's role may not see it.
//   - error: a failed query.
func (b *Builder) Chart(ctx context.Context, widget *dashboards.Widget) (*chart.Chart, error) {
	drawn, visible, err := b.Build(ctx, widget)
	if err != nil || !visible {
		return nil, err
	}

	return drawn.Chart, nil
}

// Due reports whether a widget may show something new since it was drawn.
// A chart or a value gains a point once per [charts.Step]. An hour over 200
// points gains one every 18 s. A reading in between changes only its newest
// point. It is therefore due once that much time has passed. Other widgets
// are always due.
//
// Parameters:
//   - widget: the widget.
//   - drawn: when it was last drawn, or the zero time for never.
//
// Returns:
//   - bool: true when it should be drawn again.
func (b *Builder) Due(widget *dashboards.Widget, drawn time.Time) bool {
	points := pointsPerColumn * widget.Width
	if (widget.Type != dashboards.WidgetChart && widget.Type != dashboards.WidgetValue) || points < 1 {
		return true
	}

	return b.now.Sub(drawn) >= charts.Step(b.policy.Clamp(b.rangeOf(widget.Range)), points)
}

// chartOf converts readings to a chart in the caller's units, time zone,
// and clock.
//
// Parameters:
//   - result: the readings.
//   - widget: the widget.
//
// Returns:
//   - chart.Chart: the chart.
func (b *Builder) chartOf(result *charts.Result, widget *dashboards.Widget) chart.Chart {
	drawn := chart.Chart{
		From: result.From, To: result.To, Location: b.location, Lines: make([]chart.Line, 0, len(result.Lines)),
		Step: result.Step(), Width: columnWidth * float64(widget.Width),
		Height: chartHeights[widget.Height], Clock12: b.preferences.Clock == users.Clock12,
		Band: widget.Options.Band, Bare: false, ID: widget.ID, Limits: nil, Spans: nil,
	}

	for i := range result.Lines {
		line := &result.Lines[i]
		style := styleOf(&line.Series)
		unit, convert := b.unitOf(line.Series.Unit)
		points := make([]chart.Point, 0, len(line.Buckets))

		for _, bucket := range line.Buckets {
			points = append(points, chart.Point{
				Time: bucket.Time, Min: convert(bucket.Min), Avg: convert(bucket.Avg), Max: convert(bucket.Max),
			})
		}

		drawn.Lines = append(drawn.Lines, chart.Line{
			Label: style.label, Unit: unit, Color: style.color, Points: points, Dashed: style.dashed,
		})
	}

	return drawn
}

// eventOf converts an audit event of a server when it is an override.
//
// Parameters:
//   - event: the event.
//
// Returns:
//   - overview.Event: the event.
//   - bool: false for an event the widget does not list.
func (b *Builder) eventOf(event *store.Event) (overview.Event, bool) {
	detail := event.Detail
	if b.policy.Can(access.SeeOverrideActors) {
		detail = strings.TrimSpace(detail + " by " + event.Actor)
	}

	layout := "Mon 15:04"
	if b.preferences.Clock == users.Clock12 {
		layout = "Mon 3:04 PM"
	}

	at := event.Time.In(b.location).Format(layout)

	switch event.Action {
	case overrides.ActionSet:
		return overview.Event{Time: at, Label: "Override", Detail: detail, Tone: ui.ToneInfo}, true
	case overrides.ActionClear:
		return overview.Event{Time: at, Label: "Override ended", Detail: detail, Tone: ui.ToneNormal}, true
	default:
		return overview.Event{}, false
	}
}

// events lists a server's recent overrides. It leaves out who set them for a
// role that may not see that.
//
// Parameters:
//   - ctx: the request's context.
//   - widget: the events widget.
//
// Returns:
//   - []overview.Event: the events, newest first.
//   - error: a failed query.
func (b *Builder) events(ctx context.Context, widget *dashboards.Widget) ([]overview.Event, error) {
	stored, err := b.deps.Events.Events(ctx, eventScan)
	if err != nil {
		return nil, fmt.Errorf("read events: %w", err)
	}

	since := b.now.Add(-b.policy.Clamp(b.rangeOf(widget.Range)))
	events := []overview.Event{}

	for _, event := range stored {
		if event.Server != widget.Server || event.Time.Before(since) || len(events) == maxEvents {
			continue
		}

		view, ok := b.eventOf(&event)
		if ok {
			events = append(events, view)
		}
	}

	return events, nil
}

// idracSpans returns the spans that shade the time the iDRAC ran a server's
// fans. Only a chart with the option on gets them. A point that covers up to 10
// minutes is shaded for one such reading, so a short handoff shows. A longer
// point is shaded when at least half of its readings are such.
//
// Parameters:
//   - ctx: the request's context.
//   - widget: the widget.
//   - query: the chart's query.
//   - step: the time each of its points covers.
//
// Returns:
//   - []chart.Span: the spans, or nil when the chart gets none.
//   - error: a failed query.
func (b *Builder) idracSpans(
	ctx context.Context, widget *dashboards.Widget, query charts.Query, step time.Duration,
) ([]chart.Span, error) {
	if !widget.Options.ShadeIDRAC || !b.policy.Can(access.ChartControl) {
		return nil, nil
	}

	buckets, err := b.deps.Charts.Control(ctx, b.policy, widget.Server, query)
	if err != nil {
		return nil, fmt.Errorf("read fan control: %w", err)
	}

	marks := make([]chart.Mark, 0, len(buckets))

	for _, bucket := range buckets {
		mark := chart.Mark{Time: bucket.Time, Shade: ""}
		if bucket.IDRACTicks > 0 && (step <= mostShadedStep || bucket.IDRACTicks*halves >= bucket.Ticks) {
			mark.Shade = chart.ShadeIDRAC
		}

		marks = append(marks, mark)
	}

	return chart.SpansOf(marks, step), nil
}

// limitsOf returns the handoff temperatures a chart marks. Only a chart with
// the option on gets them. Each one needs a line it limits. The control
// temperature's limit also marks a chart of the CPUs, since they decide it.
//
// Parameters:
//   - widget: the widget.
//   - series: the chart's series.
//
// Returns:
//   - []chart.Limit: the limits in the caller's unit, or nil when the chart
//     gets none.
func (b *Builder) limitsOf(widget *dashboards.Widget, series []charts.SeriesInfo) []chart.Limit {
	if !widget.Options.HandoffLines {
		return nil
	}

	config, ok := b.deps.Configs.Config(widget.Server)
	if !ok {
		return nil
	}

	unit, convert := b.preferences.Degrees()
	limits := []chart.Limit{}

	for _, limit := range []struct {
		label   string
		metrics []store.Metric
		celsius float64
	}{
		{"Control limit", []store.Metric{
			store.MetricControlTemperature, store.MetricCPUMax, store.MetricCPUAverage, store.MetricCPUTemperature,
		}, config.Policy.HandoffControlTemp},
		{"Inlet limit", []store.Metric{store.MetricInletTemperature}, config.Policy.HandoffInlet},
		{"Exhaust limit", []store.Metric{store.MetricExhaustTemperature}, config.Policy.HandoffExhaust},
	} {
		shown := slices.ContainsFunc(series, func(info charts.SeriesInfo) bool {
			return slices.Contains(limit.metrics, info.Metric)
		})
		if shown && limit.celsius > 0 {
			limits = append(limits, chart.Limit{Label: limit.label, Unit: unit, Value: convert(limit.celsius)})
		}
	}

	return limits
}

// loadSpans returns the spans that shade load anticipation expected over a
// chart. A span is ramped where anticipation raised the fans. It is expected
// where anticipation held back. Only a chart with the option on gets them. A
// chart whose points each cover more than 10 minutes gets none. A load of a
// few minutes would then shade a whole point.
//
// Parameters:
//   - ctx: the request's context.
//   - widget: the widget.
//   - query: the chart's query.
//   - step: the time each of its points covers.
//
// Returns:
//   - []chart.Span: the spans, or nil when the chart gets none or its server
//     never ran anticipation.
//   - error: a failed query.
func (b *Builder) loadSpans(
	ctx context.Context, widget *dashboards.Widget, query charts.Query, step time.Duration,
) ([]chart.Span, error) {
	refs := []dashboards.SeriesRef{
		{Metric: store.MetricAnticipationExpected, Key: ""}, {Metric: store.MetricAnticipation, Key: ""},
	}

	shaded := widget.Options.ShadeAnticipation && step <= mostShadedStep

	if !shaded || !charts.Allowed(b.policy, refs[0].Metric) || !charts.Allowed(b.policy, refs[1].Metric) {
		return nil, nil
	}

	infos, err := b.resolve(ctx, widget.Server, refs)
	if err != nil || len(infos) == 0 {
		return nil, err
	}

	query.IDs = idsOf(infos)

	read, err := b.deps.Charts.Read(ctx, b.policy, query)
	if err != nil {
		return nil, fmt.Errorf("read anticipation: %w", err)
	}

	return chart.SpansOf(loadMarks(read.Lines), step), nil
}

// place puts drawn readings in a widget. They go in as a value or a chart.
// Without readings, a note says there are none.
//
// Parameters:
//   - widget: the widget.
//   - view: the widget so far.
//   - drawn: the readings, drawn.
//   - fallback: the title of a widget without readings or a title.
//   - wanted: the range the widget asked for.
//
// Returns:
//   - overview.Widget: the widget.
func (*Builder) place(
	widget *dashboards.Widget, view overview.Widget, drawn chart.Chart, fallback string, wanted time.Duration,
) overview.Widget {
	switch {
	case len(drawn.Lines) == 0:
		view.Title = titleOr(widget.Title, fallback)
		view.Empty = noReadings
	case widget.Type == dashboards.WidgetValue:
		view.Title = titleOr(widget.Title, drawn.Lines[0].Label)
		view.Value = valueOf(&drawn)
	default:
		view.Title = titleOr(widget.Title, "Last "+describeRange(wanted))
		view.Chart = &drawn
	}

	return view
}

// rangeOf returns the length of a widget's range. A widget without its own
// range takes the caller's default.
//
// Parameters:
//   - span: the widget's range, or "".
//
// Returns:
//   - [time.Duration]: the length.
func (b *Builder) rangeOf(span access.Range) time.Duration {
	if span == "" {
		span = b.preferences.DefaultRange
	}

	length, limited := span.Duration()
	if !limited {
		length, _ = access.RangeYear.Duration()
	}

	return length
}

// readings draws a chart or value widget from its series' readings. A widget
// whose metrics the role may not chart is hidden. One whose series have no
// readings yet says so.
//
// Parameters:
//   - ctx: the request's context.
//   - widget: the widget.
//   - view: the widget so far.
//
// Returns:
//   - overview.Widget: the widget.
//   - bool: false when the caller may chart none of its metrics.
//   - error: a failed query.
func (b *Builder) readings(
	ctx context.Context, widget *dashboards.Widget, view overview.Widget,
) (overview.Widget, bool, error) {
	refs := make([]dashboards.SeriesRef, 0, len(widget.Series))
	for _, ref := range widget.Series {
		if charts.Allowed(b.policy, ref.Metric) {
			refs = append(refs, ref)
		}
	}

	if len(refs) == 0 {
		return view, false, nil
	}

	infos, err := b.resolve(ctx, widget.Server, refs)
	if err != nil {
		return view, false, err
	}

	if len(infos) == 0 {
		view.Title = titleOr(widget.Title, metricStyles[refs[0].Metric].label)
		view.Empty = noReadings

		return view, true, nil
	}

	wanted := b.rangeOf(widget.Range)
	allowed := b.policy.Clamp(wanted)

	if allowed < wanted {
		view.Notice = "Last " + describeRange(allowed)
	}

	query := charts.Query{
		From: b.now.Add(-allowed), To: b.now, IDs: idsOf(infos), Points: pointsPerColumn * widget.Width,
	}

	result, err := b.deps.Charts.Read(ctx, b.policy, query)
	if err != nil {
		return view, false, fmt.Errorf("read widget %s: %w", widget.ID, err)
	}

	drawn := b.chartOf(&result, widget)

	if widget.Type == dashboards.WidgetChart {
		drawn.Limits = b.limitsOf(widget, infos)

		drawn.Spans, err = b.spansOf(ctx, widget, query, drawn.Step)
		if err != nil {
			return view, false, fmt.Errorf("read widget %s: %w", widget.ID, err)
		}
	}

	return b.place(widget, view, drawn, metricStyles[refs[0].Metric].label, wanted), true, nil
}

// resolve finds series on a server among those the caller may chart.
//
// Parameters:
//   - ctx: the request's context.
//   - server: the server.
//   - refs: the series.
//
// Returns:
//   - []charts.SeriesInfo: the series found, in the order asked for.
//   - error: a failed query.
func (b *Builder) resolve(
	ctx context.Context, server string, refs []dashboards.SeriesRef,
) ([]charts.SeriesInfo, error) {
	catalog, ok := b.catalogs[server]
	if !ok {
		var err error

		catalog, err = b.deps.Charts.Catalog(ctx, server, b.policy)
		if err != nil {
			return nil, fmt.Errorf("read series of %s: %w", server, err)
		}

		b.catalogs[server] = catalog
	}

	found := make([]charts.SeriesInfo, 0, len(refs))

	for _, ref := range refs {
		index := slices.IndexFunc(catalog, func(info charts.SeriesInfo) bool {
			return info.Metric == ref.Metric && info.Key == ref.Key
		})
		if index >= 0 {
			found = append(found, catalog[index])
		}
	}

	return found, nil
}

// spansOf returns the stretches of time a chart shades.
//
// Parameters:
//   - ctx: the request's context.
//   - widget: the widget.
//   - query: the chart's query.
//   - step: the time each of its points covers.
//
// Returns:
//   - []chart.Span: the spans. Those of different shades may overlap.
//   - error: a failed query.
func (b *Builder) spansOf(
	ctx context.Context, widget *dashboards.Widget, query charts.Query, step time.Duration,
) ([]chart.Span, error) {
	idrac, err := b.idracSpans(ctx, widget, query, step)
	if err != nil {
		return nil, err
	}

	load, err := b.loadSpans(ctx, widget, query, step)
	if err != nil {
		return nil, err
	}

	return append(idrac, load...), nil
}

// unitOf returns how a unit shows for the caller and the conversion of its
// values. Temperatures follow the caller's unit. Other units show as stored.
//
// Parameters:
//   - unit: the stored unit.
//
// Returns:
//   - string: the unit's text.
//   - func(float64) float64: converts a stored value.
func (b *Builder) unitOf(unit charts.Unit) (string, func(float64) float64) {
	if unit == charts.UnitCelsius {
		return b.preferences.Degrees()
	}

	return unitTexts[unit], func(value float64) float64 { return value }
}

// describeRange names a range's length. Examples are "24 hours" and "7 days".
//
// Parameters:
//   - length: the length.
//
// Returns:
//   - string: its name.
func describeRange(length time.Duration) string {
	hours := int(length.Hours())

	switch {
	case hours <= 1:
		return "hour"
	case hours < hoursNamedAsHours:
		return fmt.Sprintf("%d hours", hours)
	default:
		return fmt.Sprintf("%d days", hours/hoursPerDay)
	}
}

// idsOf returns the IDs of some series.
//
// Parameters:
//   - infos: the series.
//
// Returns:
//   - []int64: their IDs in the same order.
func idsOf(infos []charts.SeriesInfo) []int64 {
	ids := make([]int64, 0, len(infos))
	for _, info := range infos {
		ids = append(ids, info.ID)
	}

	return ids
}

// loadMarks turns readings of anticipation into marks. A point with a ramp
// applied is ramped. A point with a ramp expected but none applied is
// expected. Any other point isn't shaded.
//
// Parameters:
//   - lines: the expected ramp's readings and the applied ramp's readings.
//
// Returns:
//   - []chart.Mark: a mark for each point, oldest first.
func loadMarks(lines []charts.Line) []chart.Mark {
	shades := map[time.Time]chart.Shade{}

	for _, line := range lines {
		shade := chart.ShadeExpected
		if line.Series.Metric == store.MetricAnticipation {
			shade = chart.ShadeRamped
		}

		for _, bucket := range line.Buckets {
			marked := shades[bucket.Time]
			if bucket.Max > 0 && marked != chart.ShadeRamped {
				marked = shade
			}

			shades[bucket.Time] = marked
		}
	}

	marks := make([]chart.Mark, 0, len(shades))
	for _, at := range slices.SortedFunc(maps.Keys(shades), time.Time.Compare) {
		marks = append(marks, chart.Mark{Time: at, Shade: shades[at]})
	}

	return marks
}

// styleOf returns how a series looks. It takes its metric's style. It is named
// after its sensor when the metric has one series per sensor. The metric's
// name leads unless the sensor's name already starts with it.
//
// Parameters:
//   - info: the series.
//
// Returns:
//   - seriesStyle: its style.
func styleOf(info *charts.SeriesInfo) seriesStyle {
	style, ok := metricStyles[info.Metric]
	if !ok {
		style = seriesStyle{label: string(info.Metric), color: chart.ColorText, dashed: false}
	}

	if info.Key != "" {
		name := info.Label
		if !strings.HasPrefix(strings.ToLower(name), strings.ToLower(style.label)) {
			name = style.label + " " + name
		}

		style.label = strings.TrimSpace(strings.TrimSpace(name) + " " + info.Key)
	}

	return style
}

// titleOr returns a widget's title. A widget with none gets a fallback.
//
// Parameters:
//   - title: the widget's title.
//   - fallback: the title to use without one.
//
// Returns:
//   - string: the title.
func titleOr(title, fallback string) string {
	if title != "" {
		return title
	}

	return fallback
}

// valueOf returns a value widget's latest value and its sparkline. The value
// is as of the end of its bucket. The latest bucket may still be open. Its
// end then lies past the chart's end. The value is then as of the chart's
// end instead. The page's live bar says when the page is from. The value
// therefore gives its own time only when it is older than the chart's last
// step. A percentage also fills a meter.
//
// Parameters:
//   - drawn: the widget's chart of its one series.
//
// Returns:
//   - *overview.Value: the value.
func valueOf(drawn *chart.Chart) *overview.Value {
	line := drawn.Lines[0]
	unit := strings.TrimSpace(line.Unit)

	if len(line.Points) == 0 {
		return &overview.Value{Spark: nil, Text: "–", Meter: nil, Unit: unit, Note: "No readings in range."}
	}

	spark := *drawn

	spark.Width, spark.Height, spark.Bare = sparkWidth, sparkHeight, true

	latest := line.Points[len(line.Points)-1]

	asOf := latest.Time.Add(drawn.Step)
	if asOf.After(drawn.To) {
		asOf = drawn.To
	}

	value := &overview.Value{Spark: &spark, Text: chart.FormatValue(latest.Avg), Meter: nil, Unit: unit, Note: ""}

	if asOf.Before(drawn.To.Add(-drawn.Step)) {
		value.Note = "As of " + asOf.In(drawn.Location).Format("15:04")
	}

	if line.Unit == unitTexts[charts.UnitPercent] {
		value.Meter = new(min(max(latest.Avg, 0), fullPercent))
	}

	return value
}
