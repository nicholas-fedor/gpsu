// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// database is a database that answers with a fixed error. It keeps the
// history 14 days and 400 days.
type database struct {
	// err is the answer.
	err error
}

// Ping answers with the database's error.
//
// Returns:
//   - error: the error.
func (d database) Ping(context.Context) error {
	return d.err
}

// Retention answers with the retention, or with the database's error.
//
// Returns:
//   - [store.Retention]: the retention.
//   - error: the error.
func (d database) Retention(context.Context) (store.Retention, error) {
	if d.err != nil {
		return store.Retention{}, d.err
	}

	return kept, nil
}

// kept is how long the test database keeps the history.
var kept = store.Retention{Raw: 14 * 24 * time.Hour, Rollup: 400 * 24 * time.Hour}

// TestReport covers the report. It carries gpsu's own facts and each server
// with its connection. Readiness, the database's answer, and the retention
// are included. A retention that cannot be read is zero.
func TestReport(t *testing.T) {
	t.Parallel()

	now := &clock{at: time.Unix(0, 0)}
	tracker := NewTracker(now.now)
	tracker.Watch("r720", 10*time.Second)
	tracker.Watch("r730xd", 10*time.Second)
	tracker.Record("r730xd", &control.Sample{ReadDuration: time.Millisecond})

	info := Info{Version: "v0.4.0", Driver: "sqlite"}
	servers := []Server{{Name: "r720", Address: "192.0.2.121"}, {Name: "r730xd", Address: "192.0.2.120", Observe: true}}

	report := New(Config{
		Tracker: tracker, Database: database{}, Now: now.now, Servers: func() []Server { return servers },
		Retention: database{}, Info: info,
	}).Report(t.Context())
	assert.Equal(t, info, report.Info)
	assert.Equal(t, kept, report.Retention)
	assert.Empty(t, report.DatabaseError)
	assert.Equal(t, []string{"r720"}, report.Stale)
	require.Len(t, report.Servers, 2)
	assert.Equal(t, "192.0.2.121", report.Servers[0].Address)
	assert.Equal(t, 1, report.Servers[1].Connection.Reads)

	failing := New(Config{
		Tracker: tracker, Database: database{err: errors.New("connection refused")}, Now: now.now,
		Servers: func() []Server { return nil }, Retention: database{err: errors.New("connection refused")}, Info: info,
	}).Report(t.Context())
	assert.Equal(t, "connection refused", failing.DatabaseError)
	assert.Zero(t, failing.Retention)
	assert.Empty(t, failing.Servers)
}
