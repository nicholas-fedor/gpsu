// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package forecast

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"
)

// History reads a server's past power readings.
type History interface {
	// Power returns a server's power readings between two times.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server's name.
	//   - from: the first time included.
	//   - to: the first time excluded.
	//
	// Returns:
	//   - []Reading: the readings, oldest first.
	//   - error: a failed query.
	Power(ctx context.Context, server string, from, to time.Time) ([]Reading, error)
}

// Servers says which servers anticipate load and hands each its forecast.
type Servers interface {
	// Anticipating returns the servers whose anticipation runs in any trial.
	//
	// Returns:
	//   - []string: their names.
	Anticipating() []string

	// SetForecast hands a server its forecast. A server that has left
	// ignores it.
	//
	// Parameters:
	//   - server: the server's name.
	//   - forecast: the forecast.
	SetForecast(server string, forecast *Forecast)
}

// Logger records what the service finds.
type Logger interface {
	// Info records a change in a server's forecast.
	//
	// Parameters:
	//   - ctx: carries values for the record.
	//   - msg: the message.
	//   - args: key-value pairs.
	Info(ctx context.Context, msg string, args ...any)

	// Warn records a forecast that could not be found.
	//
	// Parameters:
	//   - ctx: carries values for the record.
	//   - msg: the message.
	//   - args: key-value pairs.
	Warn(ctx context.Context, msg string, args ...any)
}

// Config is what a [Service] needs.
type Config struct {
	// History reads the power readings.
	History History

	// Servers says which servers anticipate load and takes their forecasts.
	Servers Servers

	// Log records what the service finds.
	Log Logger

	// Now returns the current time.
	Now func() time.Time
}

// Service finds each anticipating server's forecast and hands it to the
// server's controller.
type Service struct {
	// counts are how many events each server's last forecast had.
	counts map[string]int

	// wake asks Run to refresh before the hour is up.
	wake chan struct{}

	// cfg is what it uses.
	cfg Config

	// mu guards counts.
	mu sync.Mutex
}

// How often and from how much history forecasts are found.
const (
	// refreshEvery is how often every forecast is found again.
	refreshEvery = time.Hour

	// history is how far back a forecast looks.
	history = 7 * day
)

// Log keys.
const (
	keyServer = "server"
	keyEvents = "events"
	keyError  = "error"
)

// New returns the service.
//
// Parameters:
//   - cfg: what it uses.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	return &Service{counts: map[string]int{}, wake: make(chan struct{}, 1), cfg: cfg, mu: sync.Mutex{}}
}

// Forget drops what the service keeps for a server that left.
//
// Parameters:
//   - server: the server's name.
func (s *Service) Forget(server string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.counts, server)
}

// Refresh finds a server's forecast from the last week of its power readings
// and hands it to the server.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
//
// Returns:
//   - error: a failed query.
func (s *Service) Refresh(ctx context.Context, server string) error {
	now := s.cfg.Now()

	readings, err := s.cfg.History.Power(ctx, server, now.Add(-history), now)
	if err != nil {
		return fmt.Errorf("forecast: read %s: %w", server, err)
	}

	found := Find(readings)
	s.cfg.Servers.SetForecast(server, &found)

	s.mu.Lock()

	before, seen := s.counts[server]

	s.counts[server] = len(found.Events)
	s.mu.Unlock()

	if !seen || before != len(found.Events) {
		s.cfg.Log.Info(ctx, "Recurring load found", keyServer, server, keyEvents, len(found.Events))
	}

	return nil
}

// Run refreshes every anticipating server's forecast at once and then every
// hour until ctx ends. [Service.Wake] asks for a refresh sooner.
//
// Parameters:
//   - ctx: ends it.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(refreshEvery)
	defer ticker.Stop()

	for {
		s.refreshAll(ctx)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

// Wake asks Run to refresh every forecast soon, such as after a server joins
// or its settings change. Wakes that come during a refresh make one more
// refresh. It never blocks.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// refreshAll refreshes every anticipating server's forecast. A failure is
// logged. The others still refresh.
//
// Parameters:
//   - ctx: cancellation.
func (s *Service) refreshAll(ctx context.Context) {
	names := s.cfg.Servers.Anticipating()
	slices.Sort(names)

	for _, name := range names {
		if ctx.Err() != nil {
			return
		}

		err := s.Refresh(ctx, name)
		if err != nil {
			s.cfg.Log.Warn(ctx, "Finding recurring load failed", keyServer, name, keyError, err)
		}
	}
}
