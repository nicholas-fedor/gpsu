// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"slices"
	"sync"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// Tracker records each server's ticks.
type Tracker struct {
	// now returns the current time.
	now func() time.Time

	// servers are the watched servers by name.
	servers map[string]*watched

	// mu guards servers.
	mu sync.Mutex
}

// Connection is how a server's BMC has answered over the last hour.
type Connection struct {
	// LastSuccess is the last successful tick, or the zero time for none.
	LastSuccess time.Time

	// ReadP95 is the 95th percentile of the time reading took, or 0 without
	// reads.
	ReadP95 time.Duration

	// Reads counts the ticks.
	Reads int

	// Errors counts the ticks that failed to read or to send.
	Errors int

	// Failing reports that the last tick failed.
	Failing bool

	// Stale reports a server too long without a successful tick.
	Stale bool
}

// watched is one server's record.
type watched struct {
	// lastSuccess is the last successful tick.
	lastSuccess time.Time

	// ticks are the last hour's ticks from the oldest.
	ticks []tick

	// staleAfter is how long it may go without a successful tick.
	staleAfter time.Duration
}

// tick is one recorded tick.
type tick struct {
	// at is when it was recorded.
	at time.Time

	// read is how long reading took.
	read time.Duration

	// failed reports a tick that failed to read or to send.
	failed bool
}

// Window and staleness.
const (
	// window is how far back connections are summarized.
	window = time.Hour

	// staleTicks is how many intervals a server may go without a successful
	// tick before it is not ready.
	staleTicks = 3

	// minStale is the shortest a server may go without a successful tick before it is
	// not ready. A short interval then tolerates one slow reconnect.
	minStale = 30 * time.Second

	// percentile is the percentile of read times reported.
	percentile = 95
)

var _ control.Recorder = (*Tracker)(nil)

// NewTracker returns a tracker that watches no server yet.
//
// Parameters:
//   - now: returns the current time.
//
// Returns:
//   - *Tracker: the tracker.
func NewTracker(now func() time.Time) *Tracker {
	return &Tracker{now: now, servers: make(map[string]*watched), mu: sync.Mutex{}}
}

// Connection summarizes how a server's BMC has answered over the last hour.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - Connection: the summary. It is empty for a server not watched.
func (t *Tracker) Connection(server string) Connection {
	t.mu.Lock()
	defer t.mu.Unlock()

	record, ok := t.servers[server]
	if !ok {
		return Connection{}
	}

	now := t.now()
	record.prune(now)

	summary := Connection{
		LastSuccess: record.lastSuccess, ReadP95: 0, Reads: len(record.ticks), Errors: 0, Failing: false,
		Stale: record.stale(now),
	}
	reads := make([]time.Duration, 0, len(record.ticks))

	for _, past := range record.ticks {
		if past.failed {
			summary.Errors++
		}

		reads = append(reads, past.read)
	}

	if len(record.ticks) > 0 {
		summary.Failing = record.ticks[len(record.ticks)-1].failed

		slices.Sort(reads)

		summary.ReadP95 = reads[(len(reads)*percentile-1)/100]
	}

	return summary
}

// Forget stops watching a server. Its ticks are dropped.
//
// Parameters:
//   - server: the server's name.
func (t *Tracker) Forget(server string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	delete(t.servers, server)
}

// Record notes a tick.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
func (t *Tracker) Record(server string, sample *control.Sample) {
	t.mu.Lock()
	defer t.mu.Unlock()

	record, ok := t.servers[server]
	if !ok {
		return
	}

	now := t.now()
	failed := sample.ReadErr != nil || sample.SendErr != nil

	if !failed {
		record.lastSuccess = now
	}

	record.ticks = append(record.ticks, tick{at: now, read: sample.ReadDuration, failed: failed})
	record.prune(now)
}

// Stale returns the servers without a recent successful tick.
//
// Returns:
//   - []string: the sorted servers.
func (t *Tracker) Stale() []string {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.now()

	var stale []string

	for server, record := range t.servers {
		if record.stale(now) {
			stale = append(stale, server)
		}
	}

	slices.Sort(stale)

	return stale
}

// Watch adds a server. The server is stale until its first successful
// tick.
//
// Parameters:
//   - server: the server's name.
//   - interval: its tick interval.
func (t *Tracker) Watch(server string, interval time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.servers[server] = &watched{
		lastSuccess: time.Time{}, ticks: nil, staleAfter: max(staleTicks*interval, minStale),
	}
}

// prune drops the ticks older than the window.
//
// Parameters:
//   - now: the current time.
func (w *watched) prune(now time.Time) {
	first := 0
	for first < len(w.ticks) && now.Sub(w.ticks[first].at) > window {
		first++
	}

	w.ticks = w.ticks[first:]
}

// stale reports a server too long without a successful tick.
//
// Parameters:
//   - now: the current time.
//
// Returns:
//   - bool: true when it is stale.
func (w *watched) stale(now time.Time) bool {
	return w.lastSuccess.IsZero() || now.Sub(w.lastSuccess) > w.staleAfter
}
