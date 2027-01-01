// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package stream

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/sse"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	frameMocks "github.com/nicholas-fedor/gpsu/internal/web/pages/frame/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/server"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/stream/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
	widgetsMocks "github.com/nicholas-fedor/gpsu/internal/web/pages/widgets/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	fleetUI "github.com/nicholas-fedor/gpsu/internal/web/ui/fleet"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// errDown is a database that cannot be read.
var errDown = errors.New("database down")

// fakeFeed is an event stream that keeps what it is sent.
type fakeFeed struct {
	// done closes when the browser leaves.
	done chan struct{}

	// err is the failure to send an event.
	err error

	// events are the events sent.
	events []sse.Event
}

// Event keeps an event.
//
// Parameters:
//   - event: the event.
//
// Returns:
//   - error: the feed's failure.
func (f *fakeFeed) Event(event sse.Event) error {
	f.events = append(f.events, event)

	return f.err
}

// Done returns the feed's end.
//
// Returns:
//   - <-chan struct{}: closed when the browser leaves.
func (f *fakeFeed) Done() <-chan struct{} {
	return f.done
}

// controlWidget returns a widget that shows who controls a server's fans.
// It needs no readings.
//
// Parameters:
//   - id: the widget's ID.
//   - server: the server.
//
// Returns:
//   - dashboards.Widget: the widget.
func controlWidget(id, server string) dashboards.Widget {
	return dashboards.Widget{
		ID: id, Type: dashboards.WidgetControl, Title: "", Server: server, Height: dashboards.HeightSmall,
		Range: "", Series: nil, Width: 4,
		Options: dashboards.Options{HandoffLines: false, ShadeIDRAC: false, ShadeAnticipation: false, Band: false},
	}
}

// openView returns what an open page shows for a viewer with the default
// preferences. Nothing on it has been drawn.
//
// Parameters:
//   - page: the open server's page, or "".
//   - span: its history range, or "".
//   - board: the open dashboard's widgets, or nil.
//
// Returns:
//   - *view: the view.
func openView(page string, span access.Range, board []dashboards.Widget) *view {
	open := &view{
		policy: access.DefaultPolicy(auth.RoleViewer), server: page, history: nil, drawn: map[string]time.Time{},
		widgets: board, listed: nil, query: "", filter: "", fleet: false, overview: false, fans: "",
		sidebar: nil, preferences: users.DefaultPreferences(), attention: "",
	}

	if span != "" {
		history := server.HistoryWidget(page, span)
		open.history = &history
	}

	return open
}

// newStream returns the stream over a harness. Its charts hold no series.
//
// Parameters:
//   - t: the test.
//   - h: the harness.
//   - boards: reads dashboards, or nil.
//
// Returns:
//   - *Stream: the stream.
func newStream(t *testing.T, h *pagetest.Harness, boards Dashboards) *Stream {
	t.Helper()

	charts := widgetsMocks.NewMockCharts(t)
	charts.EXPECT().Catalog(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()

	return New(Deps{
		Dashboards: boards, Frame: h.Frame, Live: h.Hub, Configs: h.Configs,
		Widgets: widgets.Deps{Frame: h.Frame, Charts: charts, Configs: h.Configs, Events: nil},
	})
}

// TestLiveUpdate covers what a sample changes on a page. Every page gets its
// server's sidebar entry, fan control, badge, and time. Only the server's own
// page gets its tiles.
func TestLiveUpdate(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	pages := newStream(t, h, nil)
	percent := uint8(14)
	sample := live.Sample{
		Time: time.Date(2026, time.October, 21, 14, 30, 5, 0, time.Local), Server: "r730xd", Mode: control.ModeManual,
		CommandPercent: &percent,
	}

	open, err := pages.liveUpdate(t.Context(), &sample, openView("r730xd", "", nil))
	require.NoError(t, err)

	for _, want := range []string{
		`<hx-partial hx-target="[data-nav-status=&#39;r730xd&#39;]"`, `[data-control=&#39;r730xd&#39;]`,
		`[data-control-badge=&#39;r730xd&#39;]`, `[data-tiles=&#39;r730xd&#39;]`, `hx-target="[data-as-of]" hx-swap="innerHTML">14:30:05<`,
	} {
		assert.Contains(t, open, want)
	}

	assert.NotContains(t, open, "data-history", "no range names a history to draw")

	elsewhere, err := pages.liveUpdate(t.Context(), &sample, openView("", "", nil))
	require.NoError(t, err)
	assert.NotContains(t, elsewhere, "data-tiles")
}

// TestLiveUpdateFleet covers the Servers page. The first sample sends the list
// for the page's search and tab. Later samples send only what changed in it.
// Other pages get none of it.
func TestLiveUpdateFleet(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	view := func(cpu string) fleetUI.View {
		return fleetUI.View{HasServers: true, Rows: []fleetUI.Row{{
			Control: ui.ControlView{Server: "r730xd"}, Readings: fleetUI.Readings{CPU: cpu}, Running: true,
		}}}
	}

	lister := mocks.NewMockFleet(t)
	list := func() *mocks.MockFleet_List_Call {
		return lister.EXPECT().List(mock.Anything, "r7", "attention", mock.Anything)
	}

	list().Return(view("44 °C")).Twice()
	list().Return(view("45 °C")).Once()

	pages := newStream(t, h, nil)
	pages.deps.Fleet = lister

	sample := live.Sample{Time: time.Unix(0, 0), Server: "r730xd", Mode: control.ModeManual}
	open := openView("", "", nil)
	open.fleet, open.query, open.filter = true, "r7", "attention"

	update, err := pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.Contains(t, update, `hx-target="[data-fleet-list]"`)
	assert.Contains(t, update, `href="/servers/r730xd"`)

	update, err = pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.NotContains(t, update, "data-fleet", "the list didn't change")

	update, err = pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.Contains(t, update, `[data-fleet-cpu=&#39;r730xd&#39;]" hx-swap="innerHTML">45 °C<`)
	assert.NotContains(t, update, "data-fleet-list")

	elsewhere, err := pages.liveUpdate(t.Context(), &sample, openView("", "", nil))
	require.NoError(t, err)
	assert.NotContains(t, elsewhere, "data-fleet")
}

// TestLiveUpdateFanControl covers an Overview. A sample of any server sends who
// controls the servers' fans when that changed. The same fan control isn't sent
// again. A seventh server brings the summary. Another page gets none of it.
func TestLiveUpdateFanControl(t *testing.T) {
	t.Parallel()

	kept := make([]inventory.Server, 0, 7)
	kept = append(kept,
		inventory.Server{Settings: config.Server{Name: pagetest.Server}, Problem: "", Running: true},
		inventory.Server{Settings: config.Server{Name: "r740"}, Problem: "No template.", Running: false},
	)

	h := pagetest.New(t, auth.RoleViewer)
	stock := frameMocks.NewMockInventory(t)
	stock.EXPECT().List(mock.Anything).RunAndReturn(func(context.Context) ([]inventory.Server, error) { return kept, nil })
	h.UseInventory(stock)

	pages := newStream(t, h, nil)
	sample := live.Sample{Time: time.Unix(0, 0), Server: pagetest.Server, Mode: control.ModeManual}

	open := openView("", "", nil)
	open.overview = true

	update, err := pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.Contains(t, update, `hx-target="[data-fan-control]"`)
	assert.Contains(t, update, `id="fans-r740"`)

	update, err = pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.NotContains(t, update, "data-fan-control", "the fan control didn't change")

	for _, name := range []string{"r840", "r940", "r960", "r970", "r980"} {
		kept = append(kept, inventory.Server{Settings: config.Server{Name: name}, Problem: "No template.", Running: false})
	}

	update, err = pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.Contains(t, update, ">7 servers<")
	assert.NotContains(t, update, `id="fans-r740"`)

	elsewhere, err := pages.liveUpdate(t.Context(), &sample, openView("", "", nil))
	require.NoError(t, err)
	assert.NotContains(t, elsewhere, "data-fan-control")
}

// TestLiveUpdateSidebar covers the sidebar's servers. The first sample sends them.
// A later one sends them again only when a server joined or left. The server whose
// page is open stays marked.
func TestLiveUpdateSidebar(t *testing.T) {
	t.Parallel()

	overrides := frameMocks.NewMockOverrides(t)
	overrides.EXPECT().Get(mock.Anything).Return(nil)

	h := pagetest.NewWith(t, auth.RoleViewer, overrides)
	pages := newStream(t, h, nil)
	sample := live.Sample{Time: time.Unix(0, 0), Server: pagetest.Server, Mode: control.ModeManual}
	open := openView(pagetest.Server, "", nil)

	update, err := pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.Contains(t, update, `id="nav-Main-r730xd"`, "servers may have changed since the page was drawn")

	update, err = pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.NotContains(t, update, "data-nav-servers", "no server joined or left")

	h.Hub.Join(live.Server{Name: "r640"})

	update, err = pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.Contains(t, update, `id="nav-Main-r640"`)
	assert.Regexp(t, `id="nav-Main-r730xd"[^>]* aria-current="page"`, update)

	h.Hub.Leave("r640")

	update, err = pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.Contains(t, update, "data-nav-servers")
	assert.NotContains(t, update, "r640")
}

// TestLiveUpdateIcon covers the tab's icon. The first sample sends it, because the
// need for attention may have changed since the page was drawn. A later one sends
// it again when the need changed. A server list that can't be read fails the
// update.
func TestLiveUpdateIcon(t *testing.T) {
	t.Parallel()

	running := inventory.Server{Settings: config.Server{Name: pagetest.Server}, Problem: "", Running: true}
	stopped := inventory.Server{Settings: config.Server{Name: "r640"}, Problem: "No template.", Running: false}

	h := pagetest.New(t, auth.RoleViewer)
	stock := frameMocks.NewMockInventory(t)
	stock.EXPECT().List(mock.Anything).Return([]inventory.Server{running}, nil).Once()
	stock.EXPECT().List(mock.Anything).Return([]inventory.Server{stopped, running}, nil).Twice()
	stock.EXPECT().List(mock.Anything).Return(nil, errDown).Once()
	h.UseInventory(stock)

	pages := newStream(t, h, nil)
	sample := live.Sample{Time: time.Unix(0, 0), Server: pagetest.Server, Mode: control.ModeManual}
	open := openView("", "", nil)

	update, err := pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.Contains(t, update, `<hx-partial hx-target="[data-favicon]" hx-swap="outerHTML">`)
	assert.Contains(t, update, "/static/favicon.")

	update, err = pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.Contains(t, update, `<hx-partial hx-target="[data-favicon]" hx-swap="outerHTML">`)
	assert.Contains(t, update, "/static/favicon-critical.")

	update, err = pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.NotContains(t, update, "data-favicon", "the need didn't change")

	_, err = pages.liveUpdate(t.Context(), &sample, open)
	require.ErrorIs(t, err, errDown)
}

// TestLiveUpdateHistory covers the history chart of an open server page. A
// sample of that server redraws it. Another server's page leaves it alone.
func TestLiveUpdateHistory(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	pages := newStream(t, h, nil)
	sample := live.Sample{Time: time.Now(), Server: pagetest.Server, Mode: control.ModeAuto}

	update, err := pages.liveUpdate(t.Context(), &sample, openView(pagetest.Server, access.RangeHour, nil))
	require.NoError(t, err)
	assert.Contains(t, update, `<hx-partial hx-target="[data-history=&#39;r730xd&#39;]"`)

	update, err = pages.liveUpdate(t.Context(), &sample, openView("r720", access.RangeHour, nil))
	require.NoError(t, err)
	assert.NotContains(t, update, "data-history")
}

// TestLiveUpdateChartsDue covers charts between their points. An hour of
// history has a point every 18 s. A chart drawn more recently waits. A
// widget without readings is drawn with each sample.
func TestLiveUpdateChartsDue(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	pages := newStream(t, h, nil)
	sample := live.Sample{Time: time.Now(), Server: pagetest.Server, Mode: control.ModeAuto}
	cpu := dashboards.Widget{
		ID: "cpu", Type: dashboards.WidgetChart, Title: "", Server: pagetest.Server, Height: dashboards.HeightSmall,
		Range: access.RangeHour, Series: []dashboards.SeriesRef{{Metric: store.MetricCPUMax, Key: ""}}, Width: 4,
		Options: dashboards.Options{HandoffLines: false, ShadeIDRAC: false, ShadeAnticipation: false, Band: false},
	}
	open := openView(pagetest.Server, access.RangeHour, []dashboards.Widget{cpu, controlWidget("fans", pagetest.Server)})

	update, err := pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.Contains(t, update, "data-history")
	assert.Contains(t, update, `[data-widget=&#39;cpu&#39;]`)

	update, err = pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.NotContains(t, update, "data-history", "the history has no new point yet")
	assert.NotContains(t, update, `[data-widget=&#39;cpu&#39;]`, "the chart has no new point yet")
	assert.Contains(t, update, `[data-widget=&#39;fans&#39;]`)

	open.drawn["history"] = time.Now().Add(-18 * time.Second)

	update, err = pages.liveUpdate(t.Context(), &sample, open)
	require.NoError(t, err)
	assert.Contains(t, update, "data-history")
}

// TestLiveUpdateWidgets covers the open dashboard's widgets. A sample redraws
// the widgets that show its server. It leaves the other servers' widgets
// alone.
func TestLiveUpdateWidgets(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	pages := newStream(t, h, nil)
	sample := live.Sample{Time: time.Now(), Server: pagetest.Server, Mode: control.ModeAuto}
	board := []dashboards.Widget{controlWidget("mine", pagetest.Server), controlWidget("theirs", "r720")}

	update, err := pages.liveUpdate(t.Context(), &sample, openView("", "", board))
	require.NoError(t, err)
	assert.Contains(t, update, `<hx-partial hx-target="[data-widget=&#39;mine&#39;]"`)
	assert.NotContains(t, update, "theirs")
}

// TestBoard covers reading the open dashboard's widgets. No dashboard has
// none. Neither does one the caller can no longer see. A failed query ends
// the stream.
func TestBoard(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	boards := mocks.NewMockDashboards(t)
	board := dashboards.Dashboard{Layout: dashboards.Layout{Widgets: []dashboards.Widget{controlWidget("w", "r730xd")}}}

	boards.EXPECT().Get(mock.Anything, mock.Anything, "mine").Return(board, nil).Once()
	boards.EXPECT().Get(mock.Anything, mock.Anything, "gone").Return(dashboards.Dashboard{}, dashboards.ErrNotFound).Once()
	boards.EXPECT().Get(mock.Anything, mock.Anything, "down").Return(dashboards.Dashboard{}, errDown).Once()

	pages := newStream(t, h, boards)

	none, err := pages.board(t.Context(), &h.Caller, "")
	require.NoError(t, err)
	assert.Nil(t, none)

	widgets, err := pages.board(t.Context(), &h.Caller, "mine")
	require.NoError(t, err)
	assert.Len(t, widgets, 1)

	widgets, err = pages.board(t.Context(), &h.Caller, "gone")
	require.NoError(t, err)
	assert.Nil(t, widgets)

	_, err = pages.board(t.Context(), &h.Caller, "down")
	require.ErrorIs(t, err, errDown)
}

// TestLiveStream covers the live stream. It starts with the latest sample.
// Each new sample follows as partials until the live state closes. The page
// drew its history just before. The history waits for its next point.
func TestLiveStream(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	newStream(t, h, nil).Register(h.Router())

	go func() {
		time.Sleep(100 * time.Millisecond)
		h.Hub.Record("r730xd", &control.Sample{Time: time.Now(), Mode: control.ModeAuto})
		time.Sleep(100 * time.Millisecond)
		h.Hub.Close()
	}()

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/live?server=r730xd&range=1h",
		http.NoBody)

	response, err := h.App.Test(request, fiber.TestConfig{Timeout: 5 * time.Second})
	require.NoError(t, err)

	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	assert.Equal(t, "text/event-stream", response.Header.Get("Content-Type"))
	assert.Contains(t, string(body), "data: ")
	assert.Contains(t, string(body), "iDRAC")
	assert.Contains(t, string(body), "data-tiles")
	assert.NotContains(t, string(body), "data-history")
}

// TestLiveStreamFleet covers the Servers page's stream. It lists the servers for
// the search and the tab in its request.
func TestLiveStreamFleet(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	lister := mocks.NewMockFleet(t)
	lister.EXPECT().List(mock.Anything, "r7", "attention", mock.Anything).
		RunAndReturn(func([]frame.Server, string, string, *users.Preferences) fleetUI.View {
			// The stream ends once it has sent this list.
			go h.Hub.Close()

			return fleetUI.View{HasServers: true}
		})

	pages := newStream(t, h, nil)
	pages.deps.Fleet = lister
	pages.Register(h.Router())

	assert.Contains(t, h.Get(t, "/live?build="+url.QueryEscape(version.Build())+"&fleet=on&filter=attention&q=r7").Body, "No servers match.")
}

// TestLiveStreamOverview covers the Overview's stream. The dashboard in its
// request marks it as an Overview. It then says who controls the servers' fans.
func TestLiveStreamOverview(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	boards := mocks.NewMockDashboards(t)
	boards.EXPECT().Get(mock.Anything, mock.Anything, "first").Return(dashboards.Dashboard{ID: "first"}, nil)

	stock := frameMocks.NewMockInventory(t)
	stock.EXPECT().List(mock.Anything).RunAndReturn(func(context.Context) ([]inventory.Server, error) {
		// The stream ends once it has sent this server.
		go h.Hub.Close()

		return []inventory.Server{{Settings: config.Server{Name: "r740"}, Problem: "No template.", Running: false}}, nil
	})
	h.UseInventory(stock)

	newStream(t, h, boards).Register(h.Router())

	assert.Contains(t, h.Get(t, "/live?build="+url.QueryEscape(version.Build())+"&dashboard=first").Body, `id="fans-r740"`)
}

// TestLiveStreamWithoutSamples covers a page that connects when no server has a
// sample, such as after the last one left. It still gets the sidebar's servers and
// the tab's icon.
func TestLiveStreamWithoutSamples(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	h.Hub.Leave(pagetest.Server)

	stock := frameMocks.NewMockInventory(t)
	stock.EXPECT().List(mock.Anything).RunAndReturn(func(context.Context) ([]inventory.Server, error) {
		// The stream ends once it has sent that there are no servers.
		go h.Hub.Close()

		return nil, nil
	}).Once()
	h.UseInventory(stock)

	newStream(t, h, nil).Register(h.Router())

	body := h.Get(t, "/live?build="+url.QueryEscape(version.Build())).Body
	assert.Contains(t, body, `hx-target="[data-nav-servers=&#39;Main&#39;]"`)
	assert.Contains(t, body, `hx-target="[data-favicon]"`)
	assert.NotContains(t, body, "data-as-of", "there is no reading")
}

// TestLiveStreamFails covers a server list that can't be read when a page
// connects. The stream ends.
func TestLiveStreamFails(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	stock := frameMocks.NewMockInventory(t)
	stock.EXPECT().List(mock.Anything).Return(nil, errDown).Once()
	h.UseInventory(stock)

	newStream(t, h, nil).Register(h.Router())

	assert.NotContains(t, h.Get(t, "/live?build="+url.QueryEscape(version.Build())).Body, "data: ")
}

// TestLiveStreamOutdated covers pages that another gpsu build drew, such as after
// an update. An Overview and a Servers page load again. So does one from a build
// that didn't name itself. Their stream stays open while they load. Any other page
// may hold a form, so it follows the stream as it is.
func TestLiveStreamOutdated(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		target  string
		reloads bool
	}{
		"overview":        {target: "/live?build=old&dashboard=first", reloads: true},
		"servers page":    {target: "/live?build=old&fleet=on", reloads: true},
		"unnamed build":   {target: "/live?dashboard=first&summary=on", reloads: true},
		"server's page":   {target: "/live?build=old&server=r730xd&range=1h", reloads: false},
		"any other page":  {target: "/live?build=old", reloads: false},
		"unnamed, a form": {target: "/live", reloads: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h := pagetest.New(t, auth.RoleViewer)
			newStream(t, h, nil).Register(h.Router())

			var closed atomic.Bool

			// Each stream ends with the live state.
			time.AfterFunc(100*time.Millisecond, func() {
				closed.Store(true)
				h.Hub.Close()
			})

			body := h.Get(t, test.target).Body
			assert.True(t, closed.Load(), "a browser that connects again would cancel the page it loads")

			if test.reloads {
				assert.Contains(t, body, `data: <meta http-equiv="refresh" content="0">`)
				assert.NotContains(t, body, "data-nav-servers")
			} else {
				assert.NotContains(t, body, "http-equiv")
				assert.Contains(t, body, "data-nav-servers")
			}
		})
	}
}

// TestNext covers a stream between samples. It sends a named event at each beat
// until a sample comes or the browser leaves.
func TestNext(t *testing.T) {
	t.Parallel()

	page := &fakeFeed{done: make(chan struct{}), err: nil, events: nil}
	samples, beats := make(chan live.Sample), make(chan time.Time)

	go func() {
		beats <- time.Now()

		beats <- time.Now()

		samples <- live.Sample{Server: "r730xd"}

		close(page.done)
	}()

	sample, more, err := next(page, samples, beats)
	require.NoError(t, err)
	assert.True(t, more)
	assert.Equal(t, "r730xd", sample.Server)
	assert.Equal(t, []sse.Event{{Name: "heartbeat", Data: ""}, {Name: "heartbeat", Data: ""}}, page.events)

	_, more, err = next(page, samples, beats)
	require.NoError(t, err)
	assert.False(t, more, "the browser left")
}

// TestNextFails covers a heartbeat that can't be sent. The stream ends.
func TestNextFails(t *testing.T) {
	t.Parallel()

	beats := make(chan time.Time, 1)
	beats <- time.Now()

	_, more, err := next(&fakeFeed{done: nil, err: errDown, events: nil}, nil, beats)
	require.ErrorIs(t, err, errDown)
	assert.False(t, more)
}

// TestReload covers a page that takes long to load again. Its stream stays open.
// It sends a heartbeat every 15 seconds, even while samples come more often. A
// page that counted the stream as lost would connect again and get a second
// reload.
func TestReload(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		page := &fakeFeed{done: make(chan struct{}), err: nil, events: nil}
		samples := make(chan live.Sample)

		go func() {
			for range 10 {
				time.Sleep(5 * time.Second)

				samples <- live.Sample{Server: "r730xd"}
			}

			close(page.done)
		}()

		require.NoError(t, reload(page, samples))
		require.Len(t, page.events, 4)
		assert.Equal(t, layout.LiveReload, page.events[0].Data)
		assert.Equal(t, "heartbeat", page.events[3].Name)
		assert.Less(t, 2*heartbeat, layout.FeedTimeout)
	})
}

// TestLiveStreamClosing covers a page that connects while gpsu stops. It gets an
// error, so it waits longer before each new try.
func TestLiveStreamClosing(t *testing.T) {
	t.Parallel()

	h := pagetest.New(t, auth.RoleViewer)
	newStream(t, h, nil).Register(h.Router())
	h.Hub.Close()

	assert.Equal(t, http.StatusServiceUnavailable, h.Get(t, "/live").Status)
}
