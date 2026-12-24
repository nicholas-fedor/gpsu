// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package stream

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/sse"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/server"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	fleetUI "github.com/nicholas-fedor/gpsu/internal/web/ui/fleet"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
	overviewUI "github.com/nicholas-fedor/gpsu/internal/web/ui/overview"
	serverUI "github.com/nicholas-fedor/gpsu/internal/web/ui/server"
)

// Dashboards reads the dashboard an open Overview shows.
type Dashboards interface {
	// Get returns a dashboard the caller may see.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - caller: the user.
	//   - id: the dashboard.
	//
	// Returns:
	//   - dashboards.Dashboard: the dashboard.
	//   - error: [dashboards.ErrNotFound] for one the caller cannot see, or a
	//     failed query.
	Get(ctx context.Context, caller dashboards.Caller, id string) (dashboards.Dashboard, error)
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

// Fleet lists the servers and summarizes who runs their fans.
type Fleet interface {
	// List returns the servers a search and a tab show.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - query: the search, or "" for every server.
	//   - chosen: the tab's key, or "" for every server.
	//   - preferences: the viewer's preferences.
	//
	// Returns:
	//   - fleetUI.View: the list.
	//   - error: a failed query.
	List(ctx context.Context, query, chosen string, preferences *users.Preferences) (fleetUI.View, error)

	// Summary counts the servers by who runs their fans.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - fleetUI.Summary: the summary.
	//   - error: a failed query.
	Summary(ctx context.Context) (fleetUI.Summary, error)
}

// Deps are what the stream draws from.
type Deps struct {
	// Dashboards reads the open dashboard. Without it, the stream leaves
	// dashboards alone.
	Dashboards Dashboards

	// Frame reads preferences and says who controls each server's fans.
	Frame *frame.Frame

	// Live is the servers' live state.
	Live *live.Hub

	// Configs holds each server's configuration by name.
	Configs Configs

	// Widgets are what the open page's charts and values draw from.
	Widgets widgets.Deps

	// Fleet lists the servers for the Servers page and summarizes them for the
	// Overview.
	Fleet Fleet
}

// Stream serves the pages' live stream.
type Stream struct {
	// deps are what the stream draws from.
	deps Deps
}

// view is what the open page shows beyond its frame. The stream keeps those
// parts current too.
type view struct {
	// history is the open server page's history chart, or nil for none.
	history *dashboards.Widget

	// drawn is when each widget was last drawn, by its ID. A chart is drawn
	// again only once it may show a new point.
	drawn map[string]time.Time

	// listed is the list the stream last sent the Servers page, or nil before
	// the first.
	listed *fleetUI.View

	// policy is what the caller's role may do.
	policy access.Policy

	// server is the server whose page is open, or "".
	server string

	// query is the Servers page's search, or "".
	query string

	// filter is the key of the Servers page's tab, or "" for every server.
	filter string

	// summarized is the summary the stream last sent, or "" before the first.
	summarized string

	// attention is how urgently the fleet needed attention when the stream
	// last sent the tab's icon. The page's own load counts as the first.
	attention ui.Tone

	// preferences are the caller's preferences.
	preferences users.Preferences

	// widgets are the open dashboard's widgets, or nil for no dashboard.
	widgets []dashboards.Widget

	// fleet reports the Servers page. It lists the servers with their readings.
	fleet bool

	// summary reports an Overview that summarizes who runs the fans.
	summary bool
}

// liveRetry is how long a browser waits before following the stream again.
const liveRetry = 3 * time.Second

// New returns the live stream.
//
// Parameters:
//   - deps: what it draws from.
//
// Returns:
//   - *Stream: the stream.
func New(deps Deps) *Stream {
	return &Stream{deps: deps}
}

// Register installs the stream's route.
//
// Parameters:
//   - router: where the route goes, behind the sign-in handlers.
func (s *Stream) Register(router frame.Router) {
	router.Get("/live", s.handler())
}

// board returns the widgets of the dashboard an open Overview shows. A
// dashboard the caller can no longer see has none.
//
// Parameters:
//   - ctx: cancellation.
//   - caller: the user.
//   - id: the dashboard, or "" when no Overview is open.
//
// Returns:
//   - []dashboards.Widget: the widgets.
//   - error: a failed query.
func (s *Stream) board(ctx context.Context, caller *users.Caller, id string) ([]dashboards.Widget, error) {
	if id == "" || s.deps.Dashboards == nil {
		return nil, nil
	}

	board, err := s.deps.Dashboards.Get(ctx, dashboards.Caller{Access: caller.Access, Subject: caller.User.Subject}, id)
	if errors.Is(err, dashboards.ErrNotFound) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("read dashboard %s: %w", id, err)
	}

	return board.Layout.Widgets, nil
}

// follow sends each new sample's partials until the stream or the samples
// end.
//
// Parameters:
//   - ctx: cancellation.
//   - stream: the event stream.
//   - samples: the new samples.
//   - open: what the open page shows.
//
// Returns:
//   - error: a failure to draw or send an update.
func (s *Stream) follow(ctx context.Context, stream *sse.Stream, samples <-chan live.Sample, open *view) error {
	for {
		select {
		case sample, more := <-samples:
			if !more {
				return nil
			}

			update, err := s.liveUpdate(ctx, &sample, open)
			if err != nil {
				return err
			}

			err = stream.Event(sse.Event{Name: "", Data: update, ID: "", Retry: 0})
			if err != nil {
				return err
			}
		case <-stream.Done():
			return nil
		}
	}
}

// handler returns the handler of the pages' live stream. For each new
// sample, it sends partials of the parts of the page the sample changes.
// Query parameters say what else the page shows:
//   - server names the server whose page is open. Its tiles update too.
//   - range is that page's history range. Its history chart updates too.
//   - dashboard names the Overview's dashboard. Its widgets update too.
//   - fleet marks the Servers page. Its list updates too. filter names its tab
//     and q its search.
//
// The request is read before the stream starts. The stream then runs on its
// own while the middleware around the handler finishes with the request.
//
// Returns:
//   - fiber.Handler: the handler.
func (s *Stream) handler() fiber.Handler {
	return func(c fiber.Ctx) error {
		caller := authz.CallerOf(c)
		page, asked, dashboard := c.Query("server"), c.Query("range"), c.Query("dashboard")
		fleetOpen, summaryOpen := c.Query("fleet") != "", c.Query("summary") != ""
		filter, query := c.Query("filter"), c.Query("q")

		return sse.New(sse.Config{Retry: liveRetry, Handler: func(_ fiber.Ctx, stream *sse.Stream) error {
			ctx := stream.Context()

			open, err := s.open(ctx, &caller, page, asked, dashboard)
			if err != nil {
				return err
			}

			open.fleet, open.summary = fleetOpen, summaryOpen
			open.filter, open.query = filter, query

			samples, unsubscribe, ok := s.deps.Live.Subscribe(caller.User.Subject)
			if !ok {
				return nil
			}

			defer unsubscribe()

			return s.follow(ctx, stream, samples, open)
		}})(c)
	}
}

// liveUpdate renders what a sample changes on a page. Every page gets its
// server's sidebar entry and fan control. Every page also gets the time its
// readings are from. The server's own page also gets its tiles and history
// chart. The Servers page gets what changed in its list. The open dashboard
// gets its widgets that show the server. A chart comes only once it has room for
// a new point.
//
// Parameters:
//   - ctx: cancellation.
//   - sample: the sample.
//   - open: what the open page shows.
//
// Returns:
//   - string: the partials.
//   - error: a failure to draw them.
func (s *Stream) liveUpdate(ctx context.Context, sample *live.Sample, open *view) (string, error) {
	fans := s.deps.Frame.Control(sample.Server)
	update := layout.LiveUpdate{
		Nav: fans.Nav(sample.Server), Control: fans.View(sample.Server), Server: sample.Server,
		AsOf: frame.AsOf(sample.Time, &open.preferences), Tiles: nil,
	}

	config, own := s.deps.Configs.Config(sample.Server)

	own = own && sample.Server == open.server

	if own {
		update.Tiles = server.Tiles(&config, sample, &open.preferences)
	}

	var html strings.Builder

	err := layout.Live(update).Render(ctx, &html) //nolint:contextcheck // A templ component renders with this ctx.
	if err != nil {
		return "", fmt.Errorf("render live update: %w", err)
	}

	err = s.renderFleet(ctx, &html, open)
	if err != nil {
		return "", err
	}

	err = s.renderIcon(ctx, &html, open)
	if err != nil {
		return "", err
	}

	now := time.Now()
	builder := widgets.NewBuilder(s.deps.Widgets, open.policy, &open.preferences, now)

	if own {
		err = s.renderHistory(ctx, &html, builder, open, now)
		if err != nil {
			return "", err
		}
	}

	err = s.renderWidgets(ctx, &html, builder, sample.Server, open, now)
	if err != nil {
		return "", err
	}

	return html.String(), nil
}

// open reads what the open page shows. Its charts count as drawn now. The
// page drew them just before it followed the stream.
//
// Parameters:
//   - ctx: cancellation.
//   - caller: the user.
//   - page: the server whose page is open, or "".
//   - asked: that page's history range, or "" for no history.
//   - dashboard: the Overview's dashboard, or "" when no Overview is open.
//
// Returns:
//   - *view: what the page shows.
//   - error: a failed query.
func (s *Stream) open(ctx context.Context, caller *users.Caller, page, asked, dashboard string) (*view, error) {
	preferences, err := s.deps.Frame.Preferences(ctx, caller.User.Subject)
	if err != nil {
		return nil, err
	}

	open := &view{
		policy: caller.Access, server: page, history: nil, drawn: map[string]time.Time{}, widgets: nil,
		listed: nil, query: "", filter: "", fleet: false, summary: false, summarized: "", preferences: preferences,
		attention: ui.ToneNormal,
	}

	open.attention, err = s.deps.Frame.Attention(ctx)
	if err != nil {
		return nil, err
	}

	if asked != "" {
		history := server.HistoryWidget(page, server.HistoryRange(caller.Access, &preferences, asked))

		open.history = &history
	}

	open.widgets, err = s.board(ctx, caller, dashboard)
	if err != nil {
		return nil, err
	}

	now := time.Now()

	if open.history != nil {
		open.drawn[open.history.ID] = now
	}

	for i := range open.widgets {
		open.drawn[open.widgets[i].ID] = now
	}

	return open, nil
}

// renderFleet renders what changed about the whole fleet. The Servers
// page gets its list. An Overview that summarizes the servers gets the summary
// when it changed. Other pages get nothing.
//
// Parameters:
//   - ctx: cancellation.
//   - html: where the partials go.
//   - open: what the open page shows. It notes the summary sent.
//
// Returns:
//   - error: a failed query, or a failure to draw them.
func (s *Stream) renderFleet(ctx context.Context, html *strings.Builder, open *view) error {
	if open.fleet {
		return s.renderList(ctx, html, open)
	}

	if !open.summary {
		return nil
	}

	summary, err := s.deps.Fleet.Summary(ctx)
	if err != nil {
		return fmt.Errorf("live summary: %w", err)
	}

	var drawn strings.Builder

	err = fleetUI.LiveSummary(summary).Render(ctx, &drawn)
	if err != nil {
		return fmt.Errorf("render live summary: %w", err)
	}

	if drawn.String() != open.summarized {
		open.summarized = drawn.String()
		html.WriteString(open.summarized)
	}

	return nil
}

// renderHistory renders the open server page's history chart once it has
// room for a new point. A page without history gets nothing.
//
// Parameters:
//   - ctx: cancellation.
//   - html: where the partial goes.
//   - builder: draws for the caller.
//   - open: what the open page shows. It notes when the chart is drawn.
//   - now: the time the chart is drawn at.
//
// Returns:
//   - error: a failed query, or a failure to draw it.
func (*Stream) renderHistory(
	ctx context.Context, html *strings.Builder, builder *widgets.Builder, open *view, now time.Time,
) error {
	if open.history == nil || !builder.Due(open.history, open.drawn[open.history.ID]) {
		return nil
	}

	history, err := builder.Chart(ctx, open.history)
	if err != nil {
		return fmt.Errorf("live history: %w", err)
	}

	open.drawn[open.history.ID] = now

	err = serverUI.LiveHistory(open.server, history).Render(ctx, html)
	if err != nil {
		return fmt.Errorf("render live history: %w", err)
	}

	return nil
}

// renderIcon renders the tab's icon when the fleet's need for attention
// changed since the stream last sent it. An unchanged need sends nothing.
//
// Parameters:
//   - ctx: cancellation.
//   - html: where the partial goes.
//   - open: what the open page shows. It notes the need sent.
//
// Returns:
//   - error: a failed query, or a failure to draw it.
func (s *Stream) renderIcon(ctx context.Context, html *strings.Builder, open *view) error {
	attention, err := s.deps.Frame.Attention(ctx)
	if err != nil {
		return fmt.Errorf("live attention: %w", err)
	}

	if attention == open.attention {
		return nil
	}

	open.attention = attention

	err = layout.LiveIcon(attention).Render(ctx, html) //nolint:contextcheck // A templ component renders with this ctx.
	if err != nil {
		return fmt.Errorf("render live icon: %w", err)
	}

	return nil
}

// renderList renders what changed on the Servers page since the stream last sent
// its list. The first time it sends the whole list, because servers may have
// changed since the page was drawn.
//
// Parameters:
//   - ctx: cancellation.
//   - html: where the partials go.
//   - open: what the open page shows. It notes the list sent.
//
// Returns:
//   - error: a failed query, or a failure to draw them.
func (s *Stream) renderList(ctx context.Context, html *strings.Builder, open *view) error {
	list, err := s.deps.Fleet.List(ctx, open.query, open.filter, &open.preferences)
	if err != nil {
		return fmt.Errorf("live list: %w", err)
	}

	err = fleetUI.LiveList(open.listed, list).Render(ctx, html)
	if err != nil {
		return fmt.Errorf("render live list: %w", err)
	}

	open.listed = &list

	return nil
}

// renderWidgets renders the partials of the dashboard widgets that show a
// server. A widget the caller's role may not see is left out. So is a chart
// that can't show a new point yet.
//
// Parameters:
//   - ctx: cancellation.
//   - html: where the partials go.
//   - builder: draws for the caller.
//   - name: the sample's server.
//   - open: what the open page shows. It notes when each widget is drawn.
//   - now: the time the widgets are drawn at.
//
// Returns:
//   - error: a failure to draw them.
func (*Stream) renderWidgets(
	ctx context.Context, html *strings.Builder, builder *widgets.Builder, name string, open *view, now time.Time,
) error {
	board := open.widgets
	drawn := make([]overviewUI.Widget, 0, len(board))

	for i := range board {
		if (board[i].Server != "" && board[i].Server != name) || !builder.Due(&board[i], open.drawn[board[i].ID]) {
			continue
		}

		widget, visible, err := builder.Build(ctx, &board[i])
		if err != nil {
			return fmt.Errorf("draw widget %s: %w", board[i].ID, err)
		}

		open.drawn[board[i].ID] = now

		if visible {
			drawn = append(drawn, widget)
		}
	}

	if len(drawn) == 0 {
		return nil
	}

	err := overviewUI.LiveWidgets(drawn).Render(ctx, html)
	if err != nil {
		return fmt.Errorf("render live widgets: %w", err)
	}

	return nil
}
