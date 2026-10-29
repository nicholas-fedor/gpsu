// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fleet

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
	fleetUI "github.com/nicholas-fedor/gpsu/internal/web/ui/fleet"
)

// Servers lists the servers gpsu keeps, running or not.
type Servers interface {
	// List returns every server sorted by name.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []inventory.Server: the servers.
	//   - error: a failed query.
	List(ctx context.Context) ([]inventory.Server, error)
}

// Deps are what the page draws from.
type Deps struct {
	// Servers lists every server, or is nil to list only the running ones.
	Servers Servers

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

// entry is one server as the tabs see it.
type entry struct {
	// name is the server's name.
	name string

	// problem says why a stopped server did not start, or is "".
	problem string

	// kind is what runs a running server's fans, or "" for a stopped one.
	kind live.Controller

	// running reports a server whose fan control runs.
	running bool
}

// filter is one tab of the list.
type filter struct {
	// match reports a server the tab shows.
	match func(*entry) bool

	// key is what the tab sends as ?filter=.
	key string

	// label names it.
	label string
}

// noReading stands in for a reading gpsu doesn't have.
const noReading = "–"

// filters are the list's tabs in order. Needs attention gathers what an
// admin should look at: a server that didn't start, no readings, fans at
// their maximum, and the iDRAC running the fans after a handoff.
var filters = []filter{
	{key: "", label: "All", match: func(*entry) bool { return true }},
	{key: "attention", label: "Needs attention", match: func(server *entry) bool {
		switch {
		case !server.running:
			return true
		default:
			return server.kind == live.ControllerUnreadable || server.kind == live.ControllerMaximum ||
				server.kind == live.ControllerIDRAC
		}
	}},
	{key: "curve", label: "Curve", match: kindIs(live.ControllerCurve)},
	{key: "override", label: "Override", match: kindIs(live.ControllerOverride)},
	{key: "passive", label: "Passive", match: kindIs(live.ControllerPassive)},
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

// entries lists every server in name order with what runs its fans. Without
// a server list it lists the running servers.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []entry: the servers.
//   - error: a failed query.
func (s *Page) entries(ctx context.Context) ([]entry, error) {
	if s.deps.Servers == nil {
		running := s.deps.Live.Servers()
		listed := make([]entry, 0, len(running))

		for _, server := range running {
			listed = append(listed, entry{
				name: server.Name, problem: "", kind: s.deps.Frame.Control(server.Name).Kind, running: true,
			})
		}

		slices.SortFunc(listed, func(a, b entry) int { return strings.Compare(a.name, b.name) })

		return listed, nil
	}

	stored, err := s.deps.Servers.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list servers: %w", err)
	}

	listed := make([]entry, 0, len(stored))

	for i := range stored {
		server := &stored[i]

		listed = append(listed, entry{
			name: server.Settings.Name, problem: server.Problem, kind: "", running: server.Running,
		})

		if server.Running {
			listed[len(listed)-1].kind = s.deps.Frame.Control(server.Settings.Name).Kind
		}
	}

	return listed, nil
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
func (s *Page) rowOf(server *entry, preferences *users.Preferences) fleetUI.Row {
	if !server.running {
		return fleetUI.Row{
			Control: ui.ControlView{
				Server: server.name, Label: "Stopped", Detail: server.problem, Tone: ui.ToneCritical,
			},
			Readings: ReadingsOf(nil, preferences), Running: false,
		}
	}

	var latest *live.Sample

	if sample, ok := s.deps.Live.Latest(server.name); ok {
		latest = &sample
	}

	return fleetUI.Row{
		Control: s.deps.Frame.Control(server.name).View(server.name), Readings: ReadingsOf(latest, preferences),
		Running: true,
	}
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

	servers, err := s.entries(c.Context())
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

	counts := map[string]int{}

	for i := range servers {
		server := &servers[i]
		if !strings.Contains(strings.ToLower(server.name), strings.ToLower(query)) {
			continue
		}

		for _, tab := range filters {
			if tab.match(server) {
				counts[tab.key]++
			}
		}

		if shown(server, chosen) {
			page.Rows = append(page.Rows, s.rowOf(server, &view.Preferences))
		}
	}

	for _, tab := range filters {
		page.Controls.Filters = append(page.Controls.Filters,
			ui.Filter{Key: tab.key, Label: tab.label, Count: counts[tab.key]})
	}

	return frame.Render(c, view.Shell, fleetUI.Page(page))
}

// kindIs returns a match for running servers whose fans one kind of fan
// control runs.
//
// Parameters:
//   - kind: the kind.
//
// Returns:
//   - func(*entry) bool: true for such a server.
func kindIs(kind live.Controller) func(*entry) bool {
	return func(server *entry) bool { return server.running && server.kind == kind }
}

// shown reports whether a tab shows a server. A tab gpsu doesn't know shows
// every server.
//
// Parameters:
//   - server: the server.
//   - key: the tab's key.
//
// Returns:
//   - bool: true when the tab shows it.
func shown(server *entry, key string) bool {
	for _, tab := range filters {
		if tab.key == key {
			return tab.match(server)
		}
	}

	return true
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
