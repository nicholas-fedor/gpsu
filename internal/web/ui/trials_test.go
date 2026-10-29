// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestTrialLabel covers naming a trial. An empty trial is disabled. A trial
// gpsu doesn't know shows as stored.
func TestTrialLabel(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Disabled", TrialLabel(""))
	assert.Equal(t, "Record only", TrialLabel("record"))
	assert.Equal(t, "Enabled", TrialLabel("on"))
	assert.Equal(t, "sometimes", TrialLabel("sometimes"))
}
