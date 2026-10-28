// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"context"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Database is the database the status checks.
type Database interface {
	// Ping checks that the database answers.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - error: why it does not answer.
	Ping(ctx context.Context) error
}

// Info is what gpsu knows about itself when it starts.
type Info struct {
	// Started is when gpsu started.
	Started time.Time

	// Version is gpsu's version.
	Version string

	// Commit is the commit gpsu was built from.
	Commit string

	// MetricsListen is the address of the metrics and health checks.
	MetricsListen string

	// Driver names the database such as "sqlite".
	Driver string

	// Issuer is the identity provider's issuer, or "" without one. A report
	// reads it from [Config.Issuer] at the time.
	Issuer string

	// Startup are the startup settings gpsu started with. Secrets show only
	// as files or keys in Vault.
	Startup []config.Setting
}

// Server is a server gpsu controls and how its BMC answers.
type Server struct {
	// Name is the server's name.
	Name string

	// Address is its BMC's address.
	Address string

	// Connection is how its BMC has answered over the last hour. The report
	// fills it in.
	Connection Connection

	// Passive reports a server whose fans gpsu only watches.
	Passive bool
}

// Report is how gpsu is doing now.
type Report struct {
	// Info is what gpsu knows about itself.
	Info Info

	// DatabaseError says why the database does not answer, or is "".
	DatabaseError string

	// Servers are the servers by name with how their BMCs answer.
	Servers []Server

	// Stale are the servers too long without a successful tick.
	Stale []string

	// Retention is how long the history stays, or zero when it cannot be
	// read.
	Retention store.Retention

	// DatabaseLatency is how long the database took to answer.
	DatabaseLatency time.Duration
}

// Config is what a Service reports from.
type Config struct {
	// Tracker records each server's ticks.
	Tracker *Tracker

	// Database is the database to check.
	Database Database

	// Now returns the current time.
	Now func() time.Time

	// Servers returns the servers gpsu controls in name order.
	Servers func() []Server

	// Issuer returns the identity provider's issuer, or "" without one. It
	// is nil when sign-in is off.
	Issuer func() string

	// Retention says how long the history stays.
	Retention store.Retentions

	// Info is what gpsu knows about itself.
	Info Info
}

// Service reports how gpsu is doing.
type Service struct {
	// cfg is what it reports from.
	cfg Config
}

// New returns a service.
//
// Parameters:
//   - cfg: what it reports from.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	return &Service{cfg: cfg}
}

// Report checks the database and summarizes each server.
//
// Parameters:
//   - ctx: cancellation. It also bounds the database check.
//
// Returns:
//   - Report: how gpsu is doing.
func (s *Service) Report(ctx context.Context) Report {
	report := Report{
		Info: s.cfg.Info, DatabaseError: "", Servers: nil, Retention: store.Retention{Raw: 0, Rollup: 0},
		Stale: s.cfg.Tracker.Stale(), DatabaseLatency: 0,
	}

	if s.cfg.Issuer != nil {
		report.Info.Issuer = s.cfg.Issuer()
	}

	start := s.cfg.Now()

	err := s.cfg.Database.Ping(ctx)
	if err != nil {
		report.DatabaseError = err.Error()
	}

	report.DatabaseLatency = s.cfg.Now().Sub(start)

	kept, err := s.cfg.Retention.Retention(ctx)
	if err == nil {
		report.Retention = kept
	}

	servers := s.cfg.Servers()

	report.Servers = make([]Server, 0, len(servers))

	for _, server := range servers {
		server.Connection = s.cfg.Tracker.Connection(server.Name)
		report.Servers = append(report.Servers, server)
	}

	return report
}
