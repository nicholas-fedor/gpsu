// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package signin

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestExpiry covers when a browser login ends. Within its session length it
// ends 12 hours after its last use. Near the end of its session length that
// end comes first.
func TestExpiry(t *testing.T) {
	t.Parallel()

	limits := Defaults()
	created := time.Date(2026, time.October, 27, 12, 0, 0, 0, time.UTC)

	assert.Equal(t, created.Add(12*time.Hour), limits.Expiry(created, created))

	late := created.Add(7*24*time.Hour - time.Hour)
	assert.Equal(t, created.Add(7*24*time.Hour), limits.Expiry(created, late))
}

// TestWait covers the wait after failures. Five failures are free. The wait
// then doubles from 30 seconds and stops at 15 minutes.
func TestWait(t *testing.T) {
	t.Parallel()

	limits := Defaults()

	for failures := range 5 {
		assert.Zero(t, limits.Wait(failures), "%+v", failures)
	}

	want := []time.Duration{
		30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute,
		15 * time.Minute,
	}
	for i, wait := range want {
		assert.Equal(t, wait, limits.Wait(5+i), "%+v", 5+i)
	}

	assert.Equal(t, 15*time.Minute, limits.Wait(1000), "a long run of failures stops at the longest wait")
}

// TestText covers limits as text and back. Unset limits stay unset. The
// second-factor switch survives the round trip.
func TestText(t *testing.T) {
	t.Parallel()

	set := Limits{IdleTimeout: 2 * time.Hour, Failures: 3, RequireSecondFactor: true}

	text := set.Text()
	assert.Equal(t, Text{IdleTimeout: "2h", Failures: "3", RequireSecondFactor: true}, text)

	back, err := text.Limits()
	require.NoError(t, err)
	assert.Equal(t, set, back)
	assert.False(t, Defaults().RequireSecondFactor, "a second factor is required of admins only by default")
}

// TestCheck covers the bounds. Unset limits take their defaults and pass.
// A value outside its bounds is refused with what to fix. So is a session
// shorter than the idle timeout and a longest wait shorter than the first.
func TestCheck(t *testing.T) {
	t.Parallel()

	require.NoError(t, (&Limits{}).check())
	require.NoError(t, (&Limits{
		IdleTimeout: 5 * time.Minute, SessionLength: 90 * 24 * time.Hour, FirstWait: time.Second,
		LongestWait: time.Hour, Failures: 20,
	}).check())

	for want, limits := range map[string]Limits{
		"can't be negative":                        {Failures: -1},
		"idle timeout must be from 5m to 720h":     {IdleTimeout: time.Minute},
		"session length must be from 2h":           {IdleTimeout: 2 * time.Hour, SessionLength: time.Hour},
		"session length must be from 12h to 2160h": {SessionLength: 100 * 24 * time.Hour},
		"first wait must be from 1s to 10m":        {FirstWait: time.Hour},
		"longest wait must be from 5m to 1h":       {FirstWait: 5 * time.Minute, LongestWait: time.Minute},
		"from 1 to 20":                             {Failures: 21},
	} {
		err := limits.check()
		require.ErrorIs(t, err, ErrInvalid, want)
		assert.ErrorContains(t, err, want)
	}
}
