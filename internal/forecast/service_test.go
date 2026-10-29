// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package forecast

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// query is one question to a history.
type query struct {
	// from and to bound the times.
	from, to time.Time

	// server is the server's name.
	server string
}

// fakeHistory returns fixed readings for each server. A server it lacks
// fails.
type fakeHistory struct {
	// readings are each server's readings.
	readings map[string][]Reading

	// queries are the questions it answered.
	queries []query

	// mu guards spans.
	mu sync.Mutex
}

// fakeLog keeps the messages it records.
type fakeLog struct {
	// infos and warns are the messages.
	infos, warns []string

	// mu guards infos and warns.
	mu sync.Mutex
}

// countingServers counts the forecasts each server receives.
type countingServers struct {
	// got are the forecasts by server.
	got map[string][]*Forecast

	// mu guards got.
	mu sync.Mutex
}

// errDown is a store that fails.
var errDown = errors.New("store down")

// Power returns a server's readings or fails.
//
// Parameters:
//   - _: cancellation.
//   - server: the server's name.
//   - from: the first time included.
//   - to: the first time excluded.
//
// Returns:
//   - []Reading: the readings.
//   - error: errDown for a server it lacks.
func (f *fakeHistory) Power(_ context.Context, server string, from, to time.Time) ([]Reading, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.queries = append(f.queries, query{from: from, to: to, server: server})

	readings, ok := f.readings[server]
	if !ok {
		return nil, errDown
	}

	return readings, nil
}

// Info keeps a message.
//
// Parameters:
//   - _: values for the record.
//   - msg: the message.
//   - _: key-value pairs.
func (f *fakeLog) Info(_ context.Context, msg string, _ ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.infos = append(f.infos, msg)
}

// Warn keeps a message.
//
// Parameters:
//   - _: values for the record.
//   - msg: the message.
//   - _: key-value pairs.
func (f *fakeLog) Warn(_ context.Context, msg string, _ ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.warns = append(f.warns, msg)
}

// Anticipating names two servers.
//
// Returns:
//   - []string: their names.
func (*countingServers) Anticipating() []string { return []string{"r730xd", "r720"} }

// SetForecast keeps a forecast.
//
// Parameters:
//   - server: the server.
//   - forecast: its forecast.
func (c *countingServers) SetForecast(server string, forecast *Forecast) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.got[server] = append(c.got[server], forecast)
}

// count returns how many forecasts a server received.
//
// Parameters:
//   - server: the server.
//
// Returns:
//   - int: the count.
func (c *countingServers) count(server string) int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return len(c.got[server])
}

// TestRefresh covers one server's refresh. It reads the last week. The
// server gets what Find finds. A changed
// count of events is logged once. A failed query hands nothing over.
func TestRefresh(t *testing.T) {
	t.Parallel()

	readings := readingsOf(4, load{days: []int{0, 1, 2, 3}, start: 12 * time.Hour, length: 8 * time.Minute, watts: 40})
	now := readings[len(readings)-1].Time
	history := &fakeHistory{readings: map[string][]Reading{"r730xd": readings}, queries: nil, mu: sync.Mutex{}}
	servers := &countingServers{got: map[string][]*Forecast{}, mu: sync.Mutex{}}
	log := &fakeLog{infos: nil, warns: nil, mu: sync.Mutex{}}
	service := New(Config{History: history, Servers: servers, Log: log, Now: func() time.Time { return now }})

	require.NoError(t, service.Refresh(t.Context(), "r730xd"))
	require.NoError(t, service.Refresh(t.Context(), "r730xd"))
	require.ErrorIs(t, service.Refresh(t.Context(), "r720"), errDown)

	assert.Equal(t, query{from: now.Add(-7 * day), to: now, server: "r730xd"}, history.queries[0])
	require.Equal(t, 2, servers.count("r730xd"))
	require.Len(t, servers.got["r730xd"][0].Events, 1)
	assert.Equal(t, 4, servers.got["r730xd"][0].Events[0].Days)
	assert.Zero(t, servers.count("r720"))
	assert.Equal(t, []string{"Recurring load found"}, log.infos, "the same count isn't logged again")

	service.Forget("r730xd")
	assert.Empty(t, service.counts)
}

// TestRun covers the refresh loop. It refreshes every anticipating server at
// once and every hour. A wake refreshes sooner. A server whose query fails
// is logged, and the others still refresh. It stops when its context ends.
func TestRun(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		history := &fakeHistory{readings: map[string][]Reading{"r730xd": nil}, queries: nil, mu: sync.Mutex{}}
		log := &fakeLog{infos: nil, warns: nil, mu: sync.Mutex{}}
		servers := &countingServers{got: map[string][]*Forecast{}, mu: sync.Mutex{}}
		service := New(Config{History: history, Servers: servers, Log: log, Now: time.Now})
		ctx, cancel := context.WithCancel(t.Context())

		done := make(chan struct{})

		go func() {
			defer close(done)

			service.Run(ctx)
		}()

		synctest.Wait()
		assert.Equal(t, 1, servers.count("r730xd"), "at once")
		assert.Zero(t, servers.count("r720"), "its query failed")

		service.Wake()
		synctest.Wait()
		assert.Equal(t, 2, servers.count("r730xd"), "a wake refreshes sooner")

		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Equal(t, 3, servers.count("r730xd"), "every hour")

		cancel()
		<-done

		assert.Equal(t, []string{
			"Finding recurring load failed", "Finding recurring load failed",
			"Finding recurring load failed",
		}, log.warns)
	})
}
