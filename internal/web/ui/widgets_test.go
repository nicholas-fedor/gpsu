// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestBadgeClass covers each tone's badge, and the normal one for an
// unknown tone.
func TestBadgeClass(t *testing.T) {
	t.Parallel()

	seen := make(map[string]bool)

	for _, tone := range []Tone{ToneNormal, ToneInfo, ToneWarn, ToneCritical} {
		class := badgeClass(tone)
		assert.NotEmpty(t, class, "%+v", tone)
		assert.False(t, seen[class], "%s has its own badge", tone)
		seen[class] = true
	}

	assert.Equal(t, badgeClass(ToneNormal), badgeClass("unknown"))
}
