// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLoadLog covers the defaults, each setting in any case, and rejected
// values.
func TestLoadLog(t *testing.T) {
	t.Parallel()

	settings, err := LoadLog(envOf(nil))
	require.NoError(t, err)
	assert.Equal(t, Log{Level: LogInfo, Format: LogText}, settings)

	settings, err = LoadLog(envOf(map[string]string{EnvLogLevel: "DEBUG", EnvLogFormat: "json"}))
	require.NoError(t, err)
	assert.Equal(t, Log{Level: LogDebug, Format: LogJSON}, settings)

	settings, err = LoadLog(envOf(map[string]string{EnvLogLevel: "Trace"}))
	require.NoError(t, err)
	assert.Equal(t, LogTrace, settings.Level)

	_, err = LoadLog(envOf(map[string]string{EnvLogLevel: "verbose"}))
	require.ErrorIs(t, err, ErrInvalidSetting)

	_, err = LoadLog(envOf(map[string]string{EnvLogFormat: "xml"}))
	require.ErrorIs(t, err, ErrInvalidSetting)
}
