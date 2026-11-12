// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet

import (
	"context"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
	fleetUI "github.com/nicholas-fedor/gpsu/internal/web/ui/fleet"
)

// Deps are what the page draws from.
type Deps struct {
	// Frame builds the page's shell and says who runs each server's fans.
	Frame *frame.Frame

	// Live is the servers' live state.
	Live *live.Hub
}

// Page serves the Servers page.
type Page struct {
	// deps are what the page draws from.
	deps Deps
}

// The page's constants.
const (
	// noReading stands in for a reading gpsu doesn't have.
	noReading = "–"

	// attention is the key of the tab of servers that need attention.
	attention = "attention"

	// attentionNamed is how many servers that need attention a summary names.
	attentionNamed = 5
)

// filters are the list's tabs in order. Needs attention gathers the servers
// an admin should look at, as [frame.Server.Attention] decides.
var filters = []ui.Tab[*frame.Server]{
	{Key: "", Label: "All", Match: func(*frame.Server) bool { return true }},
	{Key: attention, Label: "Needs attention", Match: func(server *frame.Server) bool {
		return server.Attention() != ui.ToneNormal
	}},
	{Key: "curve", Label: "Curve", Match: kindIs(live.ControllerCurve)},
	{Key: "override", Label: "Override", Match: kindIs(live.ControllerOverride)},
	{Key: "passive", Label: "Passive", Match: kindIs(live.ControllerPassive)},
}

// New returns the page.
//
// Parameters:
//   - deps: what it draws from.
//
// Returns:
//   - *Page: the page.
func New(deps Deps) *Page {
	return &Page{deps: deps}
}

// ReadingsOf returns a server's latest readings as the list shows them, in
// the viewer's temperature unit.
//
// Parameters:
//   - latest: the server's latest sample, or nil before its first.
//   - preferences: the viewer's preferences.
//
// Returns:
//   - fleetUI.Readings: the readings.
func ReadingsOf(latest *live.Sample, preferences *users.Preferences) fleetUI.Readings {
	readings := fleetUI.Readings{CPU: noReading, Inlet: noReading, Fans: noReading, Power: noReading}
	if latest == nil {
		return readings
	}

	readings.CPU, readings.Inlet = temperaturesOf(latest.Temperatures, preferences)

	if latest.CommandPercent != nil {
		readings.Fans = strconv.Itoa(int(*latest.CommandPercent)) + "%"
		if rpm, ok := live.AverageRPM(latest.Fans); ok {
			readings.Fans += " · " + chart.FormatValue(rpm) + " rpm"
		}
	}

	if latest.PowerWatts != nil {
		readings.Power = strconv.Itoa(int(*latest.PowerWatts)) + " W"
	}

	return readings
}

// Register installs the page's route. Every signed-in user reaches it.
//
// Parameters:
//   - router: where the route goes, behind the sign-in handlers.
func (s *Page) Register(router frame.Router) {
	router.Get("/servers", s.show)
}

// Summary counts the servers by who runs their fans. It names the first
// servers that need attention.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - fleetUI.Summary: the summary.
//   - error: a failed query.
func (s *Page) Summary(ctx context.Context) (fleetUI.Summary, error) {
	servers, err := s.deps.Frame.Servers(ctx)
	if err != nil {
		return fleetUI.Summary{}, err
	}

	all := make([]*frame.Server, 0, len(servers))
	for i := range servers {
		all = append(all, &servers[i])
	}

	summary := fleetUI.Summary{Kinds: nil, Attention: nil, Total: len(all), Attending: 0, More: 0}

	summary.Kinds, summary.Attending = kindsOf(ui.Tabs(filters, all))
	summary.Attention, summary.More = s.attentionOf(all)

	return summary, nil
}

// attentionOf names the first servers that need attention and counts the
// rest.
//
// Parameters:
//   - servers: every server.
//
// Returns:
//   - []ui.ControlView: who runs the fans of the first five.
//   - int: how many more need attention.
func (s *Page) attentionOf(servers []*frame.Server) ([]ui.ControlView, int) {
	named, more := []ui.ControlView(nil), 0

	for _, server := range servers {
		switch {
		case !ui.Shows(filters, attention, server):
		case len(named) == attentionNamed:
			more++
		default:
			named = append(named, s.controlOf(server))
		}
	}

	return named, more
}

// controlOf says who runs a server's fans. A stopped server says why it
// stopped.
//
// Parameters:
//   - server: the server.
//
// Returns:
//   - ui.ControlView: the view.
func (s *Page) controlOf(server *frame.Server) ui.ControlView {
	if !server.Running {
		return ui.ControlView{Server: server.Name, Label: "Stopped", Detail: server.Problem, Tone: server.Attention()}
	}

	return s.deps.Frame.Control(server.Name).View(server.Name)
}

// rowOf returns a server's row. A stopped server says why it stopped and
// has no readings.
//
// Parameters:
//   - server: the server.
//   - preferences: the viewer's preferences.
//
// Returns:
//   - fleetUI.Row: the row.
func (s *Page) rowOf(server *frame.Server, preferences *users.Preferences) fleetUI.Row {
	if !server.Running {
		return fleetUI.Row{Control: s.controlOf(server), Readings: ReadingsOf(nil, preferences), Running: false}
	}

	var latest *live.Sample

	if sample, ok := s.deps.Live.Latest(server.Name); ok {
		latest = &sample
	}

	return fleetUI.Row{Control: s.controlOf(server), Readings: ReadingsOf(latest, preferences), Running: true}
}

// show draws the Servers page. ?q= searches the names. ?filter= picks a tab.
// The page follows the live stream for its rows.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) show(c fiber.Ctx) error {
	view, err := s.deps.Frame.Page(c, "Servers", "servers")
	if err != nil {
		return err
	}

	view.Follow("fleet", "on")

	servers, err := s.deps.Frame.Servers(c.Context())
	if err != nil {
		return err
	}

	query, chosen := strings.TrimSpace(c.Query("q")), c.Query("filter")
	page := fleetUI.View{
		Rows: make([]fleetUI.Row, 0, len(servers)), HasServers: len(servers) > 0,
		Controls: ui.ListControls{
			Path: "/servers", Query: query, Chosen: chosen, Search: "Search servers", Placeholder: "Search by name",
			Narrow: "Filter servers", Filters: nil,
		},
	}

	found := make([]*frame.Server, 0, len(servers))

	for i := range servers {
		server := &servers[i]
		if !strings.Contains(strings.ToLower(server.Name), strings.ToLower(query)) {
			continue
		}

		found = append(found, server)

		if ui.Shows(filters, chosen, server) {
			page.Rows = append(page.Rows, s.rowOf(server, &view.Preferences))
		}
	}

	page.Controls.Filters = ui.Tabs(filters, found)

	return frame.Render(c, view.Shell, fleetUI.Page(page))
}

// kindsOf splits the counted tabs into the kinds of fan control in use and
// the count that needs attention. It leaves out every server's tab and kinds
// no server has.
//
// Parameters:
//   - tabs: the tabs with their counts.
//
// Returns:
//   - []ui.Filter: the kinds in use.
//   - int: how many servers need attention.
func kindsOf(tabs []ui.Filter) ([]ui.Filter, int) {
	var (
		kinds     []ui.Filter
		attending int
	)

	for _, tab := range tabs {
		switch {
		case tab.Key == attention:
			attending = tab.Count
		case tab.Key != "" && tab.Count > 0:
			kinds = append(kinds, tab)
		default:
		}
	}

	return kinds, attending
}

// kindIs returns a match for running servers whose fans one kind of fan
// control runs.
//
// Parameters:
//   - kind: the kind.
//
// Returns:
//   - func(*frame.Server) bool: true for such a server.
func kindIs(kind live.Controller) func(*frame.Server) bool {
	return func(server *frame.Server) bool { return server.Running && server.Kind == kind }
}

// temperaturesOf returns the hottest CPU and the inlet in the viewer's unit.
//
// Parameters:
//   - temperatures: the temperature readings.
//   - preferences: the viewer's preferences.
//
// Returns:
//   - cpu: the hottest CPU, or "–" without a CPU reading.
//   - inlet: the inlet, or "–" without an inlet reading.
func temperaturesOf(
	temperatures []live.Temperature, preferences *users.Preferences,
) (cpu, inlet string) { //nolint:nonamedreturns // Same-type returns need names.
	degrees, convert := preferences.Degrees()

	cpu, inlet = noReading, noReading

	hottest, found := 0.0, false

	for _, reading := range temperatures {
		switch reading.Role {
		case control.RoleCPU:
			if !found || reading.Celsius > hottest {
				hottest, found = reading.Celsius, true
			}
		case control.RoleInlet:
			inlet = frame.Temperature(reading.Celsius, degrees, convert)
		default:
		}
	}

	if found {
		cpu = frame.Temperature(hottest, degrees, convert)
	}

	return cpu, inlet
}
