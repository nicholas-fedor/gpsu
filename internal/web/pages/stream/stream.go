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
	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/overview"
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

// Fleet lists the servers.
type Fleet interface {
	// List returns the servers a search and a tab show.
	//
	// Parameters:
	//   - servers: every server.
	//   - query: the search, or "" for every server.
	//   - chosen: the tab's key, or "" for every server.
	//   - preferences: the viewer's preferences.
	//
	// Returns:
	//   - fleetUI.View: the list.
	List(servers []frame.Server, query, chosen string, preferences *users.Preferences) fleetUI.View
}

// feed is the event stream of one open page.
type feed interface {
	// Event sends an event.
	//
	// Parameters:
	//   - event: the event.
	//
	// Returns:
	//   - error: a failure to send it.
	Event(event sse.Event) error

	// Done ends when the browser leaves or gpsu stops.
	//
	// Returns:
	//   - <-chan struct{}: closed at the end.
	Done() <-chan struct{}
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

	// Fleet lists the servers for the Servers page.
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

	// sidebar is the servers the stream last sent the sidebar, or nil before
	// the first.
	sidebar []layout.NavServer

	// policy is what the caller's role may do.
	policy access.Policy

	// server is the server whose page is open, or "".
	server string

	// query is the Servers page's search, or "".
	query string

	// filter is the key of the Servers page's tab, or "" for every server.
	filter string

	// fans is the Overview's fan control the stream last sent, or "" before
	// the first.
	fans string

	// attention is how urgently the fleet needed attention when the stream
	// last sent the tab's icon, or "" before the first.
	attention ui.Tone

	// preferences are the caller's preferences.
	preferences users.Preferences

	// widgets are the open dashboard's widgets, or nil for no dashboard.
	widgets []dashboards.Widget

	// fleet reports the Servers page. It lists the servers with their readings.
	fleet bool

	// overview reports an Overview. It says who controls the servers' fans.
	overview bool
}

// heartbeat is how often the stream sends an empty event, so an open page can
// tell a quiet stream from a lost one. The page can miss two of them before it
// connects again.
const heartbeat = layout.FeedTimeout / 3

// heartbeatEvent names that event. htmx puts only events without a name in the
// page.
const heartbeatEvent = "heartbeat"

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

// follow sends the fleet's state at once and then each new sample's partials
// until the stream or the samples end. No sample may follow a page's connection,
// such as when the last server left while the page loaded.
//
// Parameters:
//   - ctx: cancellation.
//   - stream: the event stream.
//   - samples: the new samples.
//   - open: what the open page shows.
//
// Returns:
//   - error: a failure to draw or send an update.
func (s *Stream) follow(ctx context.Context, stream feed, samples <-chan live.Sample, open *view) error {
	var state strings.Builder

	err := s.renderFleet(ctx, &state, open)
	if err != nil {
		return err
	}

	err = send(stream, state.String())
	if err != nil {
		return err
	}

	beats := time.NewTicker(heartbeat)
	defer beats.Stop()

	for {
		sample, more, err := next(stream, samples, beats.C)
		if err != nil || !more {
			return err
		}

		update, err := s.liveUpdate(ctx, &sample, open)
		if err != nil {
			return err
		}

		err = send(stream, update)
		if err != nil {
			return err
		}
	}
}

// handler returns the handler of the pages' live stream. For each new
// sample, it sends partials of the parts of the page the sample changes.
// Query parameters say what else the page shows:
//   - server names the server whose page is open. Its tiles update too.
//   - range is that page's history range. Its history chart updates too.
//   - dashboard names the Overview's dashboard. Its widgets update too. So does
//     who controls the servers' fans.
//   - fleet marks the Servers page. Its list updates too. filter names its tab
//     and q its search.
//   - build names the gpsu build that drew the page. An Overview or a Servers page
//     from another build may lack the parts this one updates. It loads again
//     instead. Any other page may hold a form someone is filling in, so it stays.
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
		fleetOpen, filter, query := c.Query("fleet") != "", c.Query("filter"), c.Query("q")
		outdated := c.Query("build") != version.Build() && (fleetOpen || dashboard != "")

		if s.deps.Live.Closed() {
			return fiber.ErrServiceUnavailable
		}

		// htmx hides the middleware's own heartbeat from the page, so the stream
		// sends its own instead.
		return sse.New(sse.Config{DisableHeartbeat: true, Handler: func(_ fiber.Ctx, stream *sse.Stream) error {
			ctx := stream.Context()

			samples, unsubscribe, ok := s.deps.Live.Subscribe(caller.User.Subject)
			if !ok {
				return nil
			}

			defer unsubscribe()

			if outdated {
				return reload(stream, samples)
			}

			open, err := s.open(ctx, &caller, page, asked, dashboard)
			if err != nil {
				return err
			}

			open.fleet, open.filter, open.query = fleetOpen, filter, query

			return s.follow(ctx, stream, samples, open)
		}})(c)
	}
}

// liveUpdate renders what a sample changes on a page. Every page gets its
// server's sidebar entry and fan control. Every page also gets the time its
// readings are from. Its sidebar's servers and its tab's icon come when they
// changed. The server's own page also gets its tiles and history chart. The
// Servers page gets what changed in its list. The Overview gets who controls the
// servers' fans when that changed. Its dashboard gets the widgets that show the
// server. A chart comes only once it has room for a new point.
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
		listed: nil, query: "", filter: "", fleet: false, overview: dashboard != "", fans: "",
		preferences: preferences, sidebar: nil, attention: "",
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

// renderFleet renders what changed about the whole fleet since the stream last
// sent it. Every page gets its shell. The Servers page also gets its list. An
// Overview also gets who controls the servers' fans. All of it comes from one
// list of the servers, so the parts agree.
//
// Parameters:
//   - ctx: cancellation.
//   - html: where the partials go.
//   - open: what the open page shows. It notes what is sent.
//
// Returns:
//   - error: a failed query, or a failure to draw them.
func (s *Stream) renderFleet(ctx context.Context, html *strings.Builder, open *view) error {
	servers, err := s.deps.Frame.Servers(ctx)
	if err != nil {
		return fmt.Errorf("live servers: %w", err)
	}

	err = renderShell(ctx, html, servers, open)
	if err != nil {
		return err
	}

	switch {
	case open.fleet:
		return s.renderList(ctx, html, servers, open)
	case open.overview:
		return renderFanControl(ctx, html, servers, open)
	default:
		return nil
	}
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

// renderList renders what changed on the Servers page since the stream last sent
// its list. The first time it sends the whole list, because servers may have
// changed since the page was drawn.
//
// Parameters:
//   - ctx: cancellation.
//   - html: where the partials go.
//   - servers: every server.
//   - open: what the open page shows. It notes the list sent.
//
// Returns:
//   - error: a failure to draw them.
func (s *Stream) renderList(ctx context.Context, html *strings.Builder, servers []frame.Server, open *view) error {
	list := s.deps.Fleet.List(servers, open.query, open.filter, &open.preferences)

	err := fleetUI.LiveList(open.listed, list).Render(ctx, html)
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

// next waits for the next sample. Until then it sends a heartbeat at each beat.
//
// Parameters:
//   - stream: the event stream.
//   - samples: the new samples.
//   - beats: when to send a heartbeat.
//
// Returns:
//   - live.Sample: the sample.
//   - bool: false once the stream or the samples end.
//   - error: a failure to send a heartbeat.
func next(stream feed, samples <-chan live.Sample, beats <-chan time.Time) (live.Sample, bool, error) {
	for {
		select {
		case sample, more := <-samples:
			return sample, more, nil
		case <-stream.Done():
			return live.Sample{}, false, nil
		case <-beats:
			err := stream.Event(sse.Event{Name: heartbeatEvent, Data: "", ID: "", Retry: 0})
			if err != nil {
				return live.Sample{}, false, fmt.Errorf("send heartbeat: %w", err)
			}
		}
	}
}

// reload makes the browser load the page again. The stream stays open until the
// browser leaves the page or the samples end. A browser whose stream ends connects
// again within a second. A second reload would then cancel a slow page's first one.
//
// Parameters:
//   - stream: the event stream.
//   - samples: the new samples. The page gets none of them.
//
// Returns:
//   - error: a failure to send the reload.
func reload(stream feed, samples <-chan live.Sample) error {
	beats := time.NewTicker(heartbeat)
	defer beats.Stop()

	err := send(stream, layout.LiveReload)

	for more := true; more && err == nil; {
		_, more, err = next(stream, samples, beats.C)
	}

	return err
}

// renderFanControl renders who controls the servers' fans on an Overview when
// that changed since the stream last sent it.
//
// Parameters:
//   - ctx: cancellation.
//   - html: where the partial goes.
//   - servers: every server.
//   - open: what the open page shows. It notes the fan control sent.
//
// Returns:
//   - error: a failure to draw it.
func renderFanControl(ctx context.Context, html *strings.Builder, servers []frame.Server, open *view) error {
	var drawn strings.Builder

	err := overviewUI.LiveFanControl(overview.FanControl(servers)).Render(ctx, &drawn)
	if err != nil {
		return fmt.Errorf("render live fan control: %w", err)
	}

	if drawn.String() != open.fans {
		open.fans = drawn.String()
		html.WriteString(open.fans)
	}

	return nil
}

// renderShell renders what changed around the page since the stream last sent it.
// The sidebar's servers come when one joined or left. The tab's icon comes when
// the fleet's need for attention changed. Both also come the first time, because
// servers may have changed since the page was drawn.
//
// Parameters:
//   - ctx: cancellation.
//   - html: where the partials go.
//   - servers: every server.
//   - open: what the open page shows. It notes the servers and the need sent.
//
// Returns:
//   - error: a failure to draw them.
func renderShell(ctx context.Context, html *strings.Builder, servers []frame.Server, open *view) error {
	sidebar := frame.Sidebar(servers)

	//nolint:contextcheck // A templ component renders with this ctx.
	err := layout.LiveServers(open.sidebar, sidebar, open.server).Render(ctx, html)
	if err != nil {
		return fmt.Errorf("render live sidebar: %w", err)
	}

	open.sidebar = sidebar

	attention := frame.Attention(servers)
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

// send sends a live update to the page.
//
// Parameters:
//   - stream: the event stream.
//   - update: the update's HTML.
//
// Returns:
//   - error: a failure to send it.
func send(stream feed, update string) error {
	return stream.Event(sse.Event{Name: "", Data: update, ID: "", Retry: 0})
}
