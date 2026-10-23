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
)

// database is a database that answers with a fixed error.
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

// TestReport covers the report. It carries gpsu's own facts and each server
// with its connection. Readiness and the database's answer are included.
func TestReport(t *testing.T) {
	t.Parallel()

	now := &clock{at: time.Unix(0, 0)}
	tracker := NewTracker(now.now)
	tracker.Watch("r720", 10*time.Second)
	tracker.Watch("r730xd", 10*time.Second)
	tracker.Record("r730xd", &control.Sample{ReadDuration: time.Millisecond})

	info := Info{Version: "v0.4.0", Driver: "sqlite"}
	servers := []Server{{Name: "r720", Address: "192.0.2.121"}, {Name: "r730xd", Address: "192.0.2.120", Observe: true}}

	report := New(Config{Tracker: tracker, Database: database{}, Now: now.now, Servers: func() []Server { return servers }, Info: info}).
		Report(t.Context())
	assert.Equal(t, info, report.Info)
	assert.Empty(t, report.DatabaseError)
	assert.Equal(t, []string{"r720"}, report.Stale)
	require.Len(t, report.Servers, 2)
	assert.Equal(t, "192.0.2.121", report.Servers[0].Address)
	assert.Equal(t, 1, report.Servers[1].Connection.Reads)

	failing := New(Config{
		Tracker: tracker, Database: database{err: errors.New("connection refused")}, Now: now.now, Servers: func() []Server { return nil },
		Info: info,
	}).Report(t.Context())
	assert.Equal(t, "connection refused", failing.DatabaseError)
	assert.Empty(t, failing.Servers)
}
