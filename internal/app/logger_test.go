// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// TestLogger covers each format and the level filter.
func TestLogger(t *testing.T) {
	t.Parallel()

	var text bytes.Buffer

	textLog := newLogger(&text, config.Log{Level: config.LogInfo, Format: config.LogText})
	textLog.Debug(t.Context(), "Hidden")
	textLog.Info(t.Context(), "Shown", "server", "r730xd")
	textLog.Warn(t.Context(), "Failed")

	assert.NotContains(t, text.String(), "Hidden")
	assert.Contains(t, text.String(), `level=INFO msg=Shown server=r730xd`)
	assert.Contains(t, text.String(), `level=WARN msg=Failed`)

	var json bytes.Buffer

	jsonLog := newLogger(&json, config.Log{Level: config.LogDebug, Format: config.LogJSON})
	jsonLog.Debug(t.Context(), "Shown", "percent", 11)

	assert.Contains(t, json.String(), `"level":"DEBUG","msg":"Shown","percent":11`)
}
