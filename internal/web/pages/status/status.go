// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/status"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	statusUI "github.com/nicholas-fedor/gpsu/internal/web/ui/status"
)

// Reporter reports how gpsu is doing.
type Reporter interface {
	// Report checks the database and summarizes each server.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - status.Report: how gpsu is doing.
	Report(ctx context.Context) status.Report
}

// Deps are what the page draws from.
type Deps struct {
	// Frame builds the page's shell and says who controls each server's fans.
	Frame *frame.Frame

	// Status reports how gpsu is doing.
	Status Reporter
}

// Page serves the Status page.
type Page struct {
	// deps are what the page draws from.
	deps Deps
}

// Durations.
const (
	// day is 24 hours.
	day = 24 * time.Hour

	// pingTimeout bounds the database check.
	pingTimeout = 2 * time.Second
)

// New returns the Status page.
//
// Parameters:
//   - deps: what it draws from.
//
// Returns:
//   - *Page: the page.
func New(deps Deps) *Page {
	return &Page{deps: deps}
}

// Register installs the page's route. Only admins reach it.
//
// Parameters:
//   - router: where the route goes, behind the sign-in handlers.
func (s *Page) Register(router frame.Router) {
	router.With(authz.RequireRole(auth.RoleAdmin)).Get("/status", s.show)
}

// now returns the current time.
//
// Returns:
//   - [time.Time]: the time.
func (*Page) now() time.Time {
	return time.Now()
}

// show draws the page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failure to write.
func (s *Page) show(c fiber.Ctx) error {
	view, err := s.deps.Frame.Page(c, "Status", "status")
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(c.Context(), pingTimeout)
	defer cancel()

	report := s.deps.Status.Report(ctx)
	page := statusUI.View{
		Summary: summaryOf(&report.Info, s.now(), view.Preferences.Location()), Startup: startupOf(report.Info.Startup),
		Connections: make([]statusUI.Connection, 0, len(report.Servers)), Services: servicesOf(&report),
		Retention: retentionOf(report.Retention),
	}

	for i := range report.Servers {
		server := &report.Servers[i]
		session, tone := sessionOf(&server.Connection)

		page.Connections = append(page.Connections, statusUI.Connection{
			Server: server.Name, Address: server.Address, Session: session, ReadTime: readTime(&server.Connection),
			Errors: strconv.Itoa(server.Connection.Errors), Control: s.deps.Frame.Control(server.Name).Label,
			Tone: tone,
		})
	}

	return frame.Render(c, view.Shell, statusUI.Page(page))
}

// days names a retention. An example is "14 days". A retention that could
// not be read is "–".
//
// Parameters:
//   - length: the retention.
//
// Returns:
//   - string: its name.
func days(length time.Duration) string {
	switch count := int(length / day); {
	case length <= 0:
		return "–"
	case count == 1:
		return "1 day"
	case count > 1:
		return strconv.Itoa(count) + " days"
	default:
		return length.String()
	}
}

// readTime names how long reads take at the slow end.
//
// Parameters:
//   - connection: the BMC's connection.
//
// Returns:
//   - string: the read time, such as "38 ms p95", or "–" without reads.
func readTime(connection *status.Connection) string {
	switch p95 := connection.ReadP95; {
	case connection.Reads == 0:
		return "–"
	case p95 >= time.Second:
		return strconv.FormatFloat(p95.Seconds(), 'f', 1, 64) + " s p95"
	default:
		return strconv.FormatInt(p95.Milliseconds(), 10) + " ms p95"
	}
}

// retentionOf says how long gpsu keeps each kind of data.
//
// Parameters:
//   - kept: how long the history stays, or zero when it cannot be read.
//
// Returns:
//   - []statusUI.Fact: the retention.
func retentionOf(kept store.Retention) []statusUI.Fact {
	return []statusUI.Fact{
		{Label: "Each reading", Value: days(kept.Raw)},
		{Label: "5-minute summaries", Value: days(kept.Rollup)},
		{Label: "Audit log", Value: "kept"},
		{Label: "Expired logins and tokens", Value: "deleted"},
	}
}

// startupOf lists the startup settings gpsu started with.
//
// Parameters:
//   - settings: the settings.
//
// Returns:
//   - []statusUI.Fact: the settings.
func startupOf(settings []config.Setting) []statusUI.Fact {
	facts := make([]statusUI.Fact, 0, len(settings))

	for _, setting := range settings {
		facts = append(facts, statusUI.Fact{Label: setting.Name, Value: setting.Value})
	}

	return facts
}

// servicesOf says how each service gpsu depends on is doing.
//
// Parameters:
//   - report: the report.
//
// Returns:
//   - []statusUI.Service: the services.
func servicesOf(report *status.Report) []statusUI.Service {
	database := statusUI.Service{
		Name: "Database", Detail: report.Info.Driver + " · answered in " +
			strconv.FormatInt(report.DatabaseLatency.Milliseconds(), 10) + " ms",
		State: "Healthy", Tone: ui.ToneNormal,
	}
	if report.DatabaseError != "" {
		database.Detail, database.State, database.Tone = report.Info.Driver+" · "+report.DatabaseError, "Unreachable",
			ui.ToneCritical
	}

	ready := statusUI.Service{
		Name: "Readiness", Detail: "Every server is reporting.", State: "Ready", Tone: ui.ToneNormal,
	}
	if len(report.Stale) > 0 {
		ready.Detail, ready.State, ready.Tone = "Not reporting: "+strings.Join(report.Stale, ", "),
			"Not ready", ui.ToneWarn
	}

	issuer := statusUI.Service{
		Name: "Identity provider", Detail: report.Info.Issuer, State: "Configured", Tone: ui.ToneNormal,
	}
	if report.Info.Issuer == "" {
		issuer.Detail, issuer.State = "Local accounts sign in without one.", "Off"
	}

	return []statusUI.Service{
		database, ready,
		{
			Name: "Metrics", Detail: report.Info.MetricsListen + " · /metrics · /healthz · /readyz", State: "Serving",
			Tone: ui.ToneNormal,
		},
		issuer,
	}
}

// sessionOf says how a BMC answers and gives its tone.
//
// Parameters:
//   - connection: the BMC's connection.
//
// Returns:
//   - string: the session's state.
//   - ui.Tone: its tone.
func sessionOf(connection *status.Connection) (string, ui.Tone) {
	switch {
	case connection.Stale && connection.Reads > 0:
		return "No recent success", ui.ToneCritical
	case connection.Failing:
		return "Failing", ui.ToneWarn
	case connection.Reads == 0:
		return "Waiting", ui.ToneNormal
	default:
		return "Open", ui.ToneNormal
	}
}

// summaryOf says gpsu's version and when it started. It also says how long
// it has run.
//
// Parameters:
//   - info: what gpsu knows about itself.
//   - now: the current time.
//   - location: the admin's time zone.
//
// Returns:
//   - string: the summary.
func summaryOf(info *status.Info, now time.Time, location *time.Location) string {
	version := "gpsu " + info.Version
	if info.Commit != "" {
		version += " (" + info.Commit + ")"
	}

	return fmt.Sprintf("%s · up %s · started %s", version, uptime(now.Sub(info.Started)),
		info.Started.In(location).Format("2006-01-02 15:04"))
}

// uptime names how long gpsu has run in its largest two units.
//
// Parameters:
//   - length: how long.
//
// Returns:
//   - string: the length, such as "12 days 4 h" or "3 h 20 min".
func uptime(length time.Duration) string {
	switch {
	case length >= day:
		return fmt.Sprintf("%d days %d h", int(length/day), int(length%day/time.Hour))
	case length >= time.Hour:
		return fmt.Sprintf("%d h %d min", int(length/time.Hour), int(length%time.Hour/time.Minute))
	default:
		return fmt.Sprintf("%d min", int(length/time.Minute))
	}
}
