// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// written logs through a new logger and returns what it wrote once flushed.
//
// Parameters:
//   - t: the test.
//   - settings: the level and format.
//   - write: logs the records.
//
// Returns:
//   - string: the output.
func written(t *testing.T, settings config.Log, write func(log *logger)) string {
	t.Helper()

	var out bytes.Buffer

	log := newLogger(&out, settings)
	write(log)
	require.NoError(t, log.Close())

	return out.String()
}

// TestLoggerText covers the text format and the level filter.
func TestLoggerText(t *testing.T) {
	t.Parallel()

	out := written(t, config.Log{Level: config.LogInfo, Format: config.LogText}, func(log *logger) {
		log.Debug(t.Context(), "Hidden")
		log.Info(t.Context(), "Shown", "server", "r730xd")
		log.Warn(t.Context(), "Failed", "error", errors.New("timeout"))
	})

	assert.NotContains(t, out, "Hidden")
	assert.Contains(t, out, "INF Shown server=r730xd")
	assert.Contains(t, out, "WRN Failed error=timeout")
	assert.NotContains(t, out, "\x1b[", "a buffer is no terminal, so lines have no color")
}

// TestLoggerJSON covers the JSON format. Each record is one object with a
// millisecond UTC timestamp.
func TestLoggerJSON(t *testing.T) {
	t.Parallel()

	out := written(t, config.Log{Level: config.LogDebug, Format: config.LogJSON}, func(log *logger) {
		log.Trace(t.Context(), "Hidden")
		log.Debug(t.Context(), "Shown", "percent", 11, "took", 1500*time.Millisecond)
	})

	lines := strings.Split(strings.TrimSpace(out), "\n")
	require.Len(t, lines, 1)

	var record map[string]any

	require.NoError(t, json.Unmarshal([]byte(lines[0]), &record))
	assert.Equal(t, "debug", record["level"])
	assert.Equal(t, "Shown", record["message"])
	assert.InDelta(t, 11, record["percent"], 0)
	assert.InDelta(t, 1500, record["took"], 0, "durations are in milliseconds")

	stamp, ok := record["time"].(string)
	require.True(t, ok)

	parsed, err := time.Parse(time.RFC3339Nano, stamp)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), parsed, time.Minute)
	assert.True(t, strings.HasSuffix(stamp, "Z"))
}

// TestLoggerTrace covers the trace level. It shows every record.
func TestLoggerTrace(t *testing.T) {
	t.Parallel()

	out := written(t, config.Log{Level: config.LogTrace, Format: config.LogJSON}, func(log *logger) {
		log.Trace(t.Context(), "Exchange")
	})

	assert.Contains(t, out, `"level":"trace"`)
}

// TestLoggerRedacts covers a secret logged as a value. It never appears in
// either format.
func TestLoggerRedacts(t *testing.T) {
	t.Parallel()

	for _, format := range []config.LogFormat{config.LogText, config.LogJSON} {
		out := written(t, config.Log{Level: config.LogInfo, Format: format}, func(log *logger) {
			log.Info(t.Context(), "Logged in", "password", secret.Secret("calvin"))
		})

		assert.NotContains(t, out, "calvin", "%+v", format)
		assert.Contains(t, out, "[redacted]", "%+v", format)
	}
}

// TestIsTerminal covers outputs that are not terminals: a buffer and a
// regular file.
func TestIsTerminal(t *testing.T) {
	t.Parallel()

	assert.False(t, isTerminal(&bytes.Buffer{}))

	file, err := os.Create(filepath.Join(t.TempDir(), "log"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, file.Close()) })

	assert.False(t, isTerminal(file))
}

// closeCounter counts the times it is closed.
type closeCounter struct {
	bytes.Buffer

	// closed counts the calls to Close.
	closed int
}

// Close counts a call.
//
// Returns:
//   - error: always nil.
func (c *closeCounter) Close() error {
	c.closed++

	return nil
}

// TestLoggerLeavesWriterOpen covers closing a logger. Its writer stays open
// for what comes after. That writer is often the process's standard error.
func TestLoggerLeavesWriterOpen(t *testing.T) {
	t.Parallel()

	for _, format := range []config.LogFormat{config.LogText, config.LogJSON} {
		out := &closeCounter{Buffer: bytes.Buffer{}, closed: 0}

		log := newLogger(out, config.Log{Level: config.LogInfo, Format: format})
		log.Info(t.Context(), "Shown")
		require.NoError(t, log.Close())

		assert.Zero(t, out.closed, "%+v", format)
		assert.Contains(t, out.String(), "Shown", "%+v", format)
	}
}
