// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"io"
	"log/slog"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// logger adapts [slog.Logger] to the domain packages' Logger interfaces.
type logger struct {
	// log writes the records.
	log *slog.Logger
}

var _ control.Logger = (*logger)(nil)

// levels maps the log settings to slog levels.
var levels = map[config.LogLevel]slog.Level{
	config.LogDebug: slog.LevelDebug,
	config.LogInfo:  slog.LevelInfo,
	config.LogWarn:  slog.LevelWarn,
}

// newLogger returns a logger that writes to writer.
//
// Parameters:
//   - writer: where records go.
//   - settings: the level and format.
//
// Returns:
//   - *logger: the logger.
func newLogger(writer io.Writer, settings config.Log) *logger {
	options := &slog.HandlerOptions{AddSource: false, Level: levels[settings.Level], ReplaceAttr: nil}

	var handler slog.Handler = slog.NewTextHandler(writer, options)

	if settings.Format == config.LogJSON {
		handler = slog.NewJSONHandler(writer, options)
	}

	return &logger{log: slog.New(handler)}
}

// Debug records detail useful when diagnosing a problem.
//
// Parameters:
//   - ctx: the request scope.
//   - msg: the static message.
//   - args: key-value pairs.
func (l *logger) Debug(ctx context.Context, msg string, args ...any) {
	//nolint:sloglint // Callers pass static messages and constant keys.
	l.log.DebugContext(ctx, msg, args...)
}

// Info records a change worth knowing about.
//
// Parameters:
//   - ctx: the request scope.
//   - msg: the static message.
//   - args: key-value pairs.
func (l *logger) Info(ctx context.Context, msg string, args ...any) {
	//nolint:sloglint // Callers pass static messages and constant keys.
	l.log.InfoContext(ctx, msg, args...)
}

// Warn records a failure that was recovered from.
//
// Parameters:
//   - ctx: the request scope.
//   - msg: the static message.
//   - args: key-value pairs.
func (l *logger) Warn(ctx context.Context, msg string, args ...any) {
	//nolint:sloglint // Callers pass static messages and constant keys.
	l.log.WarnContext(ctx, msg, args...)
}
