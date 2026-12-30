// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/forecast"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/learn"
	"github.com/nicholas-fedor/gpsu/internal/metrics"
	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/status"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages"
)

// roster answers what the API, curves, and learning ask of the servers gpsu
// runs. It reads the fleet at each question. A server that joins or leaves
// therefore shows at once. The inventory changes the fleet through it. The
// inventory can then exist before the fleet does.
type roster struct {
	// fleet runs the servers. It is set before any server joins.
	fleet *fleet.Fleet
}

// members keeps what other parts of gpsu hold for each server in step with
// the fleet.
type members struct {
	// serverState is what the daemon keeps for its servers.
	*serverState

	// ctx carries values for applying curves and logging.
	ctx context.Context //nolint:containedctx // Observer calls carry no context of their own.

	// log records what fails.
	log control.Logger

	// now returns the current time.
	now func() time.Time

	// watch reports servers that stop ticking, or is nil without
	// notifications.
	watch *notify.Watch

	// meters are each server's Prometheus series.
	meters *metrics.Recorder

	// ipmi are each server's IPMI series.
	ipmi *metrics.Instruments

	// hub is the live state of the API, or nil without an API.
	hub *live.Hub
}

var (
	_ pages.Configs     = (*roster)(nil)
	_ revisions.Servers = (*roster)(nil)
	_ learn.Servers     = (*roster)(nil)
	_ inventory.Fleet   = (*roster)(nil)
	_ forecast.Servers  = (*roster)(nil)
	_ fleet.Observer    = (*members)(nil)
)

// Add starts a server's controller.
//
// Parameters:
//   - spec: the server.
//
// Returns:
//   - error: a server the fleet refuses.
func (r *roster) Add(spec *fleet.Spec) error {
	return r.fleet.Add(spec) //nolint:wrapcheck // The roster only passes the fleet's call through.
}

// Anticipating returns the servers whose anticipation runs in any trial.
//
// Returns:
//   - []string: their names.
func (r *roster) Anticipating() []string {
	names := []string{}

	for _, name := range r.Names() {
		if spec, ok := r.fleet.Spec(name); ok && spec.Control.Anticipation.Trial.Runs() {
			names = append(names, name)
		}
	}

	return names
}

// Config returns a server's controller configuration.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - control.Config: the configuration.
//   - bool: false for a server gpsu does not run.
func (r *roster) Config(name string) (control.Config, bool) {
	spec, ok := r.fleet.Spec(name)

	return spec.Control, ok
}

// Configured returns a server's configured curve.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - curve.Curve: the curve.
//   - bool: false for a server gpsu does not run.
func (r *roster) Configured(server string) (curve.Curve, bool) {
	spec, ok := r.fleet.Spec(server)

	return spec.Control.Policy.Curve, ok
}

// Controller returns a server's controller.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - *control.Controller: the controller.
//   - bool: false for a server gpsu does not run.
func (r *roster) Controller(name string) (*control.Controller, bool) {
	return r.fleet.Controller(name)
}

// HandoffDue reports whether the iDRAC of a server in passive mode hasn't taken
// the fans back yet.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - bool: true while the fleet keeps handing them off.
func (r *roster) HandoffDue(name string) bool {
	return r.fleet.HandoffDue(name)
}

// Names returns every server's name in order.
//
// Returns:
//   - []string: the names.
func (r *roster) Names() []string {
	return r.fleet.Names()
}

// Remove stops a server's controller. It hands the fans back first.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - error: a server the fleet does not have, or the failure to hand the
//     fans back.
func (r *roster) Remove(name string) error {
	return r.fleet.Remove(name) //nolint:wrapcheck // The roster only passes the fleet's call through.
}

// Replace restarts a server's controller with a new configuration.
//
// Parameters:
//   - spec: the server.
//
// Returns:
//   - error: a server the fleet does not have or refuses.
func (r *roster) Replace(spec *fleet.Spec) error {
	return r.fleet.Replace(spec) //nolint:wrapcheck // The roster only passes the fleet's call through.
}

// Server returns what learning needs of a server.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - learn.Server: its limits and interval.
//   - bool: false for a server gpsu does not run.
func (r *roster) Server(name string) (learn.Server, bool) {
	spec, ok := r.fleet.Spec(name)

	return learn.Server{Limits: spec.Control.Limits, Interval: spec.Control.Interval}, ok
}

// Session returns a running server's session with its BMC.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - control.Session: the session.
//   - bool: false for a server gpsu does not run.
//
//nolint:ireturn // The roster only passes the fleet's call through.
func (r *roster) Session(name string) (control.Session, bool) {
	return r.fleet.Session(name)
}

// SetForecast hands a server's controller the load it expects. A server
// that left ignores it.
//
// Parameters:
//   - server: the server's name.
//   - expected: the forecast.
func (r *roster) SetForecast(server string, expected *forecast.Forecast) {
	if controller, ok := r.Controller(server); ok {
		controller.SetForecast(expected)
	}
}

// statuses returns each server for the Status page in name order.
//
// Returns:
//   - []status.Server: the servers.
func (r *roster) statuses() []status.Server {
	specs := r.fleet.Specs()
	servers := make([]status.Server, 0, len(specs))

	for i := range specs {
		servers = append(servers, status.Server{
			Connection: status.Connection{}, Name: specs[i].Control.Name, Address: specs[i].Session.Address,
			Passive: specs[i].Control.Passive,
		})
	}

	return servers
}

// HandoffChanged keeps the handoffs that are due over a restart. Open pages show the
// change.
//
// Parameters:
//   - servers: the servers that use the iDRAC.
func (m *members) HandoffChanged(servers []string) {
	m.handoffs.wake()

	if m.hub == nil {
		return
	}

	for _, server := range servers {
		m.hub.Refresh(server)
	}
}

// HandoffLost warns that another iDRAC took over the address of one that hadn't taken
// its fans back.
//
// Parameters:
//   - server: the server gpsu ran at the earlier iDRAC.
//   - address: where gpsu reached it.
func (m *members) HandoffLost(server, address string) {
	m.log.Warn(m.ctx, "Another iDRAC took over the address of one whose fans may be stuck. Run gpsu handoff "+
		"against its new address", keyServer, server, keyBMC, address)

	if m.watch != nil {
		m.watch.HandoffLost(server, address, m.now())
	}
}

// Joined starts watching a server. It picks up a stored handoff that waited for a
// server at this iDRAC. It runs the server's chosen curve and restores its stored
// override before its first tick. It asks for the server's forecast.
//
// Parameters:
//   - spec: the server.
func (m *members) Joined(spec *fleet.Spec) {
	name, interval := spec.Control.Name, spec.Control.Interval

	m.tracker.Watch(name, interval)
	m.meters.Join(name)

	if m.watch != nil {
		m.watch.Expect(name, interval, spec.Control.Passive, m.now())
	}

	if m.hub != nil {
		m.hub.Join(live.Server{
			Name: name, IntervalSeconds: interval.Seconds(), Passive: spec.Control.Passive, HandoffDue: false,
		})
	}

	m.handoffs.resume(m.ctx)
	m.chosen.ApplyTo(m.ctx, name)
	m.book.restore(m.ctx, m.log, name)
	m.forecasts.Wake()
}

// Left stops watching a server and drops what is held for it.
//
// Parameters:
//   - name: the server's name.
func (m *members) Left(name string) {
	m.tracker.Forget(name)
	m.meters.Forget(name)
	m.forecasts.Forget(name)
	m.ipmi.Forget(name)

	if m.watch != nil {
		m.watch.Forget(name)
	}

	if m.hub != nil {
		m.hub.Leave(name)
	}
}
