// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/diode"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// logger adapts [zerolog.Logger] to the domain packages' Logger interfaces.
//
// Records pass through a non-blocking buffer. A control tick therefore never
// waits on a slow log reader, such as a stalled container log driver. When
// the buffer is full, records are dropped and the drop is reported.
type logger struct {
	// buffer holds records until they are written. Close flushes it.
	buffer io.Closer

	// log writes the records.
	log zerolog.Logger
}

// timestamp stamps each record with the time in UTC to the millisecond. It
// sets the field itself, so it needs none of zerolog's package settings.
type timestamp struct{}

// Log buffer sizing.
const (
	// bufferRecords is how many records the buffer holds before it drops.
	bufferRecords = 1000

	// bufferPoll is how often the buffer is drained.
	bufferPoll = 10 * time.Millisecond
)

var _ control.Logger = (*logger)(nil)

// levels maps the log settings to zerolog levels.
var levels = map[config.LogLevel]zerolog.Level{
	config.LogTrace: zerolog.TraceLevel,
	config.LogDebug: zerolog.DebugLevel,
	config.LogInfo:  zerolog.InfoLevel,
	config.LogWarn:  zerolog.WarnLevel,
}

// newLogger returns a logger that writes to writer. Close it to flush what
// it holds.
//
// Parameters:
//   - writer: where records go.
//   - settings: the level and format.
//
// Returns:
//   - *logger: the logger.
func newLogger(writer io.Writer, settings config.Log) *logger {
	if settings.Format == config.LogText {
		out := writer

		writer = zerolog.NewConsoleWriter(func(console *zerolog.ConsoleWriter) {
			console.Out, console.NoColor, console.TimeFormat = out, !isTerminal(out), time.RFC3339
		})
	}

	buffer := diode.NewWriter(writer, bufferRecords, bufferPoll, func(missed int) {
		_, _ = fmt.Fprintf(writer, "{\"level\":\"warn\",\"message\":\"Log records dropped\",\"missed\":%d}\n", missed)
	})

	log := zerolog.New(buffer).Level(levels[settings.Level]).Hook(timestamp{})

	return &logger{buffer: buffer, log: log}
}

// Close writes the records the buffer holds.
//
// Returns:
//   - error: a failure to close the buffer.
func (l *logger) Close() error {
	return l.buffer.Close() //nolint:wrapcheck // The caller only reports it.
}

// Debug records detail useful when diagnosing a problem.
//
// Parameters:
//   - ctx: the request scope.
//   - msg: the static message.
//   - args: key-value pairs.
func (l *logger) Debug(_ context.Context, msg string, args ...any) {
	l.log.Debug().Fields(args).Msg(msg)
}

// Info records a change worth knowing about.
//
// Parameters:
//   - ctx: the request scope.
//   - msg: the static message.
//   - args: key-value pairs.
func (l *logger) Info(_ context.Context, msg string, args ...any) {
	l.log.Info().Fields(args).Msg(msg)
}

// Trace records each step in detail, such as every IPMI exchange.
//
// Parameters:
//   - ctx: the request scope.
//   - msg: the static message.
//   - args: key-value pairs.
func (l *logger) Trace(_ context.Context, msg string, args ...any) {
	l.log.Trace().Fields(args).Msg(msg)
}

// Warn records a failure that was recovered from.
//
// Parameters:
//   - ctx: the request scope.
//   - msg: the static message.
//   - args: key-value pairs.
func (l *logger) Warn(_ context.Context, msg string, args ...any) {
	l.log.Warn().Fields(args).Msg(msg)
}

// Run adds the time to a record.
//
// Parameters:
//   - event: the record.
//   - level: the record's level, which is ignored.
//   - msg: the record's message, which is ignored.
func (timestamp) Run(event *zerolog.Event, _ zerolog.Level, _ string) {
	event.Str(zerolog.TimestampFieldName, time.Now().UTC().Format("2006-01-02T15:04:05.000Z07:00"))
}

// isTerminal reports whether writer is a terminal, which gets colored lines.
//
// Parameters:
//   - writer: the writer.
//
// Returns:
//   - bool: true for a terminal.
func isTerminal(writer io.Writer) bool {
	file, ok := writer.(*os.File)
	if !ok {
		return false
	}

	info, err := file.Stat()

	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
