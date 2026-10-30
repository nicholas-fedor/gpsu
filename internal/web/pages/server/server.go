// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
	serverUI "github.com/nicholas-fedor/gpsu/internal/web/ui/server"
)

// Overrides reads and changes the servers' overrides.
type Overrides interface {
	// Clear ends a server's override early.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who ends it.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: [overrides.ErrForbidden], or a failure to store the change.
	Clear(ctx context.Context, actor overrides.Actor, server string) error

	// Get returns a server's active override.
	//
	// Parameters:
	//   - server: the server's name.
	//
	// Returns:
	//   - *control.Override: the override, or nil for none.
	Get(server string) *control.Override

	// HandAll hands every server to the iDRAC for as long as the defaults
	// say.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who hands them off.
	//   - servers: the servers' names.
	//
	// Returns:
	//   - error: [overrides.ErrForbidden], or the servers that could not be
	//     handed off.
	HandAll(ctx context.Context, actor overrides.Actor, servers []string) error

	// Set replaces a server's override.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: who sets it.
	//   - server: the server's name.
	//   - request: the override.
	//
	// Returns:
	//   - control.Override: the override set.
	//   - error: [overrides.ErrInvalid], [overrides.ErrForbidden], or a
	//     failure to store it.
	Set(ctx context.Context, actor overrides.Actor, server string, request overrides.Request) (control.Override, error)
}

// Defaults are the choices an override form offers.
type Defaults interface {
	// Overrides returns the override choices that apply now.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - defaults.Overrides: the choices.
	//   - error: a failed query.
	Overrides(ctx context.Context) (defaults.Overrides, error)
}

// Curves reads and changes which curve each server runs.
type Curves interface {
	// Get returns a server's curve and its history.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server's name.
	//
	// Returns:
	//   - revisions.View: the curve and its history.
	//   - error: [revisions.ErrUnknownServer], or a failed query.
	Get(ctx context.Context, server string) (revisions.View, error)

	// Learn lets gpsu propose revisions from a server's readings.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: [revisions.ErrForbidden], [revisions.ErrUnknownServer], or a
	//     failed statement.
	Learn(ctx context.Context, actor revisions.Actor, server string) error

	// Pin keeps a server's curve as it is.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: [revisions.ErrForbidden], or a failed statement.
	Pin(ctx context.Context, actor revisions.Actor, server string) error

	// Rollback runs an earlier revision or the configured curve.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - server: the server's name.
	//   - revisionID: the revision, or 0 for the configured curve.
	//
	// Returns:
	//   - error: [revisions.ErrForbidden], [revisions.ErrNotFound],
	//     [revisions.ErrInvalid], or a failed statement.
	Rollback(ctx context.Context, actor revisions.Actor, server string, revisionID int64) error

	// Save stores a new revision of a server's curve and runs it.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - server: the server's name.
	//   - replacement: the curve.
	//   - reason: why it changes.
	//
	// Returns:
	//   - store.Revision: the revision.
	//   - error: [revisions.ErrForbidden], [revisions.ErrUnknownServer],
	//     [revisions.ErrInvalid], or a failed statement.
	Save(
		ctx context.Context, actor revisions.Actor, server string, replacement curve.Curve, reason string,
	) (store.Revision, error)

	// Unpin lets learning propose revisions again.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: [revisions.ErrForbidden], or a failed statement.
	Unpin(ctx context.Context, actor revisions.Actor, server string) error

	// Unlearn stops gpsu from proposing revisions for a server.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: [revisions.ErrForbidden], [revisions.ErrUnknownServer], or a
	//     failed statement.
	Unlearn(ctx context.Context, actor revisions.Actor, server string) error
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
	//   - bool: false for an unknown server.
	Config(name string) (control.Config, bool)

	// Names returns every server's name in order.
	//
	// Returns:
	//   - []string: the names.
	Names() []string
}

// Deps are what a server's page draws from.
type Deps struct {
	// Frame builds the page's shell.
	Frame *frame.Frame

	// Overrides reads and changes overrides.
	Overrides Overrides

	// Defaults are the choices an override form offers.
	Defaults Defaults

	// Curves reads and changes which curve each server runs.
	Curves Curves

	// Live is the servers' live state.
	Live *live.Hub

	// Configs holds each server's configuration by name.
	Configs Configs

	// Widgets draws the history chart.
	Widgets widgets.Deps
}

// Page serves each server's page and its override forms.
type Page struct {
	// deps are what the page draws from.
	deps Deps
}

// Server page layout.
const (
	// curveWidth is the curve chart's width in SVG units.
	curveWidth = 760

	// curveHeight is its height.
	curveHeight = 240

	// historyColumns is how many of twelve columns the history spans.
	historyColumns = 8

	// gaugeHeadroom is how far past a hand-off limit a gauge's track runs.
	gaugeHeadroom = 1.15

	// gaugeFull is a full gauge.
	gaugeFull = 100
)

// historyRanges are the ranges a server's history offers. The shortest comes
// first.
var historyRanges = []access.Range{
	access.RangeHour, access.RangeSixHours, access.RangeDay, access.RangeWeek, access.RangeMonth,
}

// historySeries are the series a server's history draws.
var historySeries = []store.Metric{
	store.MetricControlTemperature, store.MetricCPUMax, store.MetricInletTemperature, store.MetricExhaustTemperature,
	store.MetricFanCommand,
}

// New returns the server page.
//
// Parameters:
//   - deps: what it draws from.
//
// Returns:
//   - *Page: the page.
func New(deps Deps) *Page {
	return &Page{deps: deps}
}

// Tiles returns a server's latest readings in the caller's temperature unit.
//
// Parameters:
//   - config: the server's configuration.
//   - latest: its latest sample, or nil before its first.
//   - preferences: the caller's preferences.
//
// Returns:
//   - []ui.Tile: the tiles.
func Tiles(config *control.Config, latest *live.Sample, preferences *users.Preferences) []ui.Tile {
	degrees, convert := preferences.Degrees()

	return tilesOf(config, latest, degrees, convert)
}

// Register installs the page's routes.
//
// Parameters:
//   - router: where the routes go, behind the sign-in handlers.
func (s *Page) Register(router frame.Router) {
	router.Post("/servers/hand-all", s.handAll)
	router.Post("/servers/:name/curve/rollback", s.rollbackCurve)
	router.Post("/servers/:name/curve/pin", s.pinCurve)
	router.Post("/servers/:name/curve/unpin", s.unpinCurve)
	router.Post("/servers/:name/curve/learn", s.learnCurve)
	router.Post("/servers/:name/curve/unlearn", s.unlearnCurve)
	router.With(authz.RequireRole(auth.RoleAdmin)).Get("/servers/:name/curve/edit", s.showEditor)
	router.With(authz.RequireRole(auth.RoleAdmin)).Post("/servers/:name/curve/edit", s.editCurve)
	router.Get("/servers/:name", s.server)
	router.Get("/servers/:name/override", s.reviewOverride)
	router.Post("/servers/:name/override", s.setOverride)
	router.Post("/servers/:name/override/end", s.endOverride)
}

// history draws a server's history chart for its page. The chart is nil
// when the caller's role may chart none of it or there are no readings yet.
//
// Parameters:
//   - c: the request.
//   - view: the page.
//   - name: the server's name.
//   - span: the range.
//
// Returns:
//   - *chart.Chart: the chart, or nil.
//   - error: a failed query.
func (s *Page) history(c fiber.Ctx, view *frame.Page, name string, span access.Range) (*chart.Chart, error) {
	builder := widgets.NewBuilder(s.deps.Widgets, view.Caller.Access, &view.Preferences, s.now())
	widget := HistoryWidget(name, span)

	drawn, err := builder.Chart(c.Context(), &widget)
	if err != nil {
		return nil, fmt.Errorf("draw history: %w", err)
	}

	return drawn, nil
}

// HistoryWidget returns the widget of a server's history chart. Its page
// draws it first. The live stream draws it again as readings arrive. It
// shades the load anticipation expected.
//
// Parameters:
//   - name: the server's name.
//   - span: the range.
//
// Returns:
//   - dashboards.Widget: the widget.
func HistoryWidget(name string, span access.Range) dashboards.Widget {
	widget := dashboards.Widget{
		ID: "history", Type: dashboards.WidgetChart, Title: "History", Server: name,
		Height: dashboards.HeightMedium, Range: span, Series: nil, Width: historyColumns,
		Options: dashboards.Options{HandoffLines: false, ShadeIDRAC: false, ShadeAnticipation: true, Band: false},
	}

	for _, metric := range historySeries {
		widget.Series = append(widget.Series, dashboards.SeriesRef{Metric: metric, Key: ""})
	}

	return widget
}

// HistoryRange returns the range a server's history shows. It is the range
// asked for when the caller's role may chart it. Otherwise it is the caller's
// default.
//
// Parameters:
//   - policy: what the caller's role may do.
//   - preferences: the caller's preferences.
//   - asked: the range asked for, or "".
//
// Returns:
//   - access.Range: the range.
func HistoryRange(policy access.Policy, preferences *users.Preferences, asked string) access.Range {
	span := access.Range(asked)
	if !slices.Contains(historyRanges, span) {
		span = preferences.DefaultRange
	}

	length, _ := span.Duration()
	if policy.Clamp(length) < length || !slices.Contains(historyRanges, span) {
		return access.RangeHour
	}

	return span
}

// now returns the current time.
//
// Returns:
//   - [time.Time]: the time.
func (*Page) now() time.Time {
	return time.Now()
}

// server draws one server's page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a server gpsu does not control, or a failed query.
func (s *Page) server(c fiber.Ctx) error {
	view, server, err := s.serverView(c)
	if err != nil {
		return err
	}

	return frame.Render(c, view.Shell, serverUI.Page(server))
}

// serverView builds the page of the server a request names. The page shows who
// controls its fans and the latest readings. It also shows the curve, the
// limits, and the history. The caller's role decides which override controls
// it shows.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - frame.Page: the page's shell and caller.
//   - serverUI.View: the server's page.
//   - error: a 404 for a server gpsu does not control, or a failed query.
func (s *Page) serverView(c fiber.Ctx) (frame.Page, serverUI.View, error) {
	name := c.Params("name")

	config, ok := s.deps.Configs.Config(name)
	if !ok {
		return frame.Page{}, serverUI.View{}, fiber.ErrNotFound
	}

	view, err := s.deps.Frame.Page(c, name, name)
	if err != nil {
		return frame.Page{}, serverUI.View{}, err
	}

	var latest *live.Sample

	if sample, read := s.deps.Live.Latest(name); read {
		latest = &sample
	}

	choices, err := s.deps.Defaults.Overrides(c.Context())
	if err != nil {
		return frame.Page{}, serverUI.View{}, fmt.Errorf("read override choices: %w", err)
	}

	degrees, convert := view.Preferences.Degrees()

	server := serverUI.View{
		History: nil, Curve: nil, Name: name,
		Summary: summaryOf(&config, degrees, convert),
		Control: s.deps.Frame.Control(name).View(name),
		Tiles:   tilesOf(&config, latest, degrees, convert), Limits: limitsOf(&config, degrees, convert),
		Ranges: nil, Override: overrideForm(&view.Caller, name, &config, &choices),
		Active:  s.activeOverride(&view, name),
		Confirm: nil, Error: "", CSRFToken: view.Shell.CSRFToken,
	}

	server.Curve, err = s.curveCard(c.Context(), &view, &config, latest)
	if err != nil {
		return frame.Page{}, serverUI.View{}, err
	}

	span := HistoryRange(view.Caller.Access, &view.Preferences, c.Query("range"))

	server.Ranges = rangeTabs(view.Caller.Access, span)
	view.Follow("range", string(span))

	server.History, err = s.history(c, &view, name, span)
	if err != nil {
		return frame.Page{}, serverUI.View{}, err
	}

	return view, server, nil
}

// rangeTabs returns the history's range tabs that the caller's role may
// chart.
//
// Parameters:
//   - policy: the caller's role's policy.
//   - active: the range shown.
//
// Returns:
//   - []serverUI.Range: the tabs.
func rangeTabs(policy access.Policy, active access.Range) []serverUI.Range {
	tabs := make([]serverUI.Range, 0, len(historyRanges))

	for _, span := range historyRanges {
		length, _ := span.Duration()
		if policy.Clamp(length) < length {
			continue
		}

		tabs = append(tabs, serverUI.Range{Label: string(span), Href: "?range=" + string(span), Active: span == active})
	}

	return tabs
}

// tilesOf returns a server's latest readings. They are the control
// temperature, each sensor, the fan speed, and the power. Each shows "–"
// before its first reading.
//
// Parameters:
//   - config: the server's configuration.
//   - latest: its latest sample, or nil before its first.
//   - degrees: the temperature unit.
//   - convert: converts a Celsius temperature to it.
//
// Returns:
//   - []ui.Tile: the tiles.
func tilesOf(config *control.Config, latest *live.Sample, degrees string, convert func(float64) float64) []ui.Tile {
	handoff := config.Policy.HandoffControlTemp
	controlTile := ui.Tile{
		Gauge: nil, Label: "Control temperature", Value: "–", Unit: degrees,
		Note: "Limit " + frame.Temperature(handoff, degrees, convert),
	}

	if latest == nil {
		latest = &live.Sample{}
	}

	if latest.ControlTemp != nil {
		controlTile.Value = chart.FormatValue(convert(*latest.ControlTemp))
		controlTile.Gauge = gaugeOf(*latest.ControlTemp, handoff)
	}

	tiles := []ui.Tile{controlTile}

	for _, reading := range latest.Temperatures {
		tiles = append(tiles, sensorTile(config, &reading, degrees, convert))
	}

	fan := ui.Tile{Gauge: nil, Label: "Fan speed", Value: "–", Unit: "%", Note: fanNote(latest.Fans)}
	if latest.CommandPercent != nil {
		fan.Value = strconv.Itoa(int(*latest.CommandPercent))
	}

	power := ui.Tile{Gauge: nil, Label: "Power", Value: "–", Unit: "W", Note: ""}
	if latest.PowerWatts != nil {
		power.Value = strconv.Itoa(int(*latest.PowerWatts))
	}

	return append(tiles, fan, power)
}

// sensorTile returns one temperature sensor's tile. The tile carries the
// sensor's limit when it has one.
//
// Parameters:
//   - config: the server's configuration.
//   - reading: the sensor's reading.
//   - degrees: the temperature unit.
//   - convert: converts a Celsius temperature to it.
//
// Returns:
//   - ui.Tile: the tile.
func sensorTile(
	config *control.Config, reading *live.Temperature, degrees string, convert func(float64) float64,
) ui.Tile {
	tile := ui.Tile{
		Gauge: nil, Label: reading.Name, Value: chart.FormatValue(convert(reading.Celsius)), Unit: degrees, Note: "",
	}

	limit := 0.0

	switch reading.Role {
	case control.RoleCPU:
		tile.Label = fmt.Sprintf("CPU · %s 0x%02X", reading.Name, reading.Number)
	case control.RoleInlet:
		tile.Label, limit = "Inlet", config.Policy.HandoffInlet
	case control.RoleExhaust:
		tile.Label, limit = "Exhaust", config.Policy.HandoffExhaust
	default:
	}

	if limit > 0 {
		tile.Gauge = gaugeOf(reading.Celsius, limit)
		tile.Note = "Limit " + frame.Temperature(limit, degrees, convert)
	}

	return tile
}

// limitsOf returns a server's policy and limits.
//
// Parameters:
//   - config: the server's configuration.
//   - degrees: the temperature unit.
//   - convert: converts a Celsius temperature to it.
//
// Returns:
//   - []serverUI.Limit: the rows.
func limitsOf(config *control.Config, degrees string, convert func(float64) float64) []serverUI.Limit {
	mode, cpus := "Active", "Hottest CPU"
	if config.Passive {
		mode = "Passive"
	}

	if config.Policy.Aggregate == control.AggregateAverage {
		cpus = "Average of CPUs"
	}

	limits := []serverUI.Limit{
		{Label: "Mode", Value: mode},
		{Label: "CPU temperature", Value: cpus},
		{Label: "Reading interval", Value: util.FormatDuration(config.Interval)},
		{Label: "Hysteresis", Value: difference(config.Policy.Hysteresis, degrees, convert)},
		{Label: "Anticipation", Value: trialOf(config.Anticipation.Trial,
			fmt.Sprintf("%g points per 10 W from %s before", config.Anticipation.Ramp,
				util.FormatDuration(config.Anticipation.Lead)))},
		{Label: "Inlet hold", Value: trialOf(config.InletHold.Trial, util.FormatDuration(config.InletHold.Hold))},
		{Label: "Speed range", Value: fmt.Sprintf("%g–%g%%", config.Limits.MinPercent, config.Limits.MaxPercent)},
		{Label: "Maximum slowdown per minute", Value: fmt.Sprintf("%g%%", config.Limits.MaxFallPerMinute)},
		{
			Label: "Control temperature limit",
			Value: frame.Temperature(config.Policy.HandoffControlTemp, degrees, convert),
		},
	}

	if config.Policy.HandoffInlet > 0 {
		limits = append(limits, serverUI.Limit{
			Label: "Inlet limit", Value: frame.Temperature(config.Policy.HandoffInlet, degrees, convert),
		})
	}

	if config.Policy.HandoffExhaust > 0 {
		limits = append(limits, serverUI.Limit{
			Label: "Exhaust limit", Value: frame.Temperature(config.Policy.HandoffExhaust, degrees, convert),
		})
	}

	return append(limits, serverUI.Limit{
		Label: "Hand off to iDRAC", Value: handoffAfterOf(&config.Limits),
	})
}

// trialOf names how a trial runs. A running trial adds its settings after a
// middle dot.
//
// Parameters:
//   - trial: the trial.
//   - detail: its settings such as "30m".
//
// Returns:
//   - string: such as "Disabled" or "Record only · 30m".
func trialOf(trial control.Trial, detail string) string {
	if !trial.Runs() {
		return ui.TrialLabel(string(trial))
	}

	return ui.TrialLabel(string(trial)) + " · " + detail
}

// handoffAfterOf says when a temperature still rising at the maximum speed
// goes to the iDRAC.
//
// Parameters:
//   - limits: the hard limits.
//
// Returns:
//   - string: such as "After 1 minute at maximum", "Right away", or "Never".
func handoffAfterOf(limits *control.Limits) string {
	after := limits.HandoffAfter

	switch {
	case limits.MaxPercent >= 100: //nolint:mnd // The fastest any fan runs.
		return "Never"
	case after <= 0:
		return "Right away"
	case after%time.Minute == 0:
		return "After " + util.Counted(int(after/time.Minute), "minute") + " at maximum"
	default:
		return "After " + util.Counted(int(after/time.Second), "second") + " at maximum"
	}
}

// summaryOf describes a server's limits in a sentence.
//
// Parameters:
//   - config: the server's configuration.
//   - degrees: the temperature unit.
//   - convert: converts a Celsius temperature to it.
//
// Returns:
//   - string: the sentence.
func summaryOf(config *control.Config, degrees string, convert func(float64) float64) string {
	return fmt.Sprintf("Fans run between %g%% and %g%%. They reach %g%% at %s.",
		config.Limits.MinPercent, config.Limits.MaxPercent, config.Limits.MaxPercent,
		frame.Temperature(config.Policy.HandoffControlTemp, degrees, convert))
}

// gaugeOf places a reading against its hand-off limit. The track runs a little
// past the limit.
//
// Parameters:
//   - value: the reading.
//   - limit: the hand-off limit.
//
// Returns:
//   - *ui.Gauge: the gauge, or nil without a limit.
func gaugeOf(value, limit float64) *ui.Gauge {
	if limit <= 0 {
		return nil
	}

	track := limit * gaugeHeadroom

	return &ui.Gauge{Fill: min(max(value/track*gaugeFull, 0), gaugeFull), Mark: limit / track * gaugeFull}
}

// fanNote says the fans' average speed.
//
// Parameters:
//   - fans: the fans that read.
//
// Returns:
//   - string: the note, or "" without fans.
func fanNote(fans []live.Fan) string {
	rpm, ok := live.AverageRPM(fans)
	if !ok {
		return ""
	}

	return chart.FormatValue(rpm) + " rpm average"
}

// difference formats a difference of Celsius temperatures in the caller's
// unit.
//
// Parameters:
//   - celsius: the difference.
//   - degrees: the unit.
//   - convert: converts a temperature to it.
//
// Returns:
//   - string: the text, such as "1 °C" or "1.8 °F".
func difference(celsius float64, degrees string, convert func(float64) float64) string {
	return chart.FormatValue(convert(celsius)-convert(0)) + "\u00a0" + degrees
}
