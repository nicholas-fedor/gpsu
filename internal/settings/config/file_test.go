// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestLimitOverridesApply covers that only the fields set change.
func TestLimitOverridesApply(t *testing.T) {
	t.Parallel()

	step, reassert, after := 10.0, 30*time.Second, 2*time.Minute
	limits := LimitOverrides{
		ReassertEvery: &reassert, HandoffHold: nil, HandoffAfter: &after, MinPercent: nil, MaxPercent: nil,
		MaxFallPerMinute: &step, ReturnMargin: nil,
	}.Apply(DefaultLimits())

	want := DefaultLimits()
	want.ReassertEvery, want.HandoffAfter, want.MaxFallPerMinute = reassert, after, step

	assert.Equal(t, want, limits)
}
