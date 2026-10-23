// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Log configures the log output.
type Log struct {
	// Level is the lowest level written.
	Level LogLevel

	// Format is the line format.
	Format LogFormat
}

// LogLevel is the lowest level a log writes.
type LogLevel string

// LogFormat is a log's line format.
type LogFormat string

// Log levels.
const (
	// LogTrace writes every message. That includes each IPMI exchange.
	LogTrace LogLevel = "trace"

	// LogDebug writes every message but the per-exchange ones.
	LogDebug LogLevel = "debug"

	// LogInfo writes failures and changes worth knowing about.
	LogInfo LogLevel = "info"

	// LogWarn writes only failures.
	LogWarn LogLevel = "warn"
)

// Log formats.
const (
	// LogText writes readable lines for a terminal. They are in color when the
	// output is a terminal.
	LogText LogFormat = "text"

	// LogJSON writes one JSON object per line for a log collector.
	LogJSON LogFormat = "json"
)

// Environment variables of the log output.
const (
	// EnvLogLevel sets [Log.Level].
	EnvLogLevel = "GPSU_LOG_LEVEL"

	// EnvLogFormat sets [Log.Format].
	EnvLogFormat = "GPSU_LOG_FORMAT"
)

// errUnknownValue reports a value outside a fixed set.
var errUnknownValue = errors.New("unknown value")

// LoadLog reads the log settings from the environment. They default to info
// and text.
//
// Parameters:
//   - lookupEnv: reads the environment.
//
// Returns:
//   - Log: the settings.
//   - error: [ErrInvalidSetting] for an unknown level or format.
func LoadLog(lookupEnv LookupEnv) (Log, error) {
	settings := Log{Level: LogInfo, Format: LogText}

	if value, ok := lookupEnv(EnvLogLevel); ok {
		level := LogLevel(strings.ToLower(value))
		if !slices.Contains([]LogLevel{LogTrace, LogDebug, LogInfo, LogWarn}, level) {
			return Log{}, fmt.Errorf("%w: $%s: %w %q, want trace, debug, info, or warn",
				ErrInvalidSetting, EnvLogLevel, errUnknownValue, value)
		}

		settings.Level = level
	}

	if value, ok := lookupEnv(EnvLogFormat); ok {
		format := LogFormat(strings.ToLower(value))
		if !slices.Contains([]LogFormat{LogText, LogJSON}, format) {
			return Log{}, fmt.Errorf("%w: $%s: %w %q, want text or json",
				ErrInvalidSetting, EnvLogFormat, errUnknownValue, value)
		}

		settings.Format = format
	}

	return settings, nil
}
