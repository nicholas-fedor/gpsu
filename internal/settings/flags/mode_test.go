// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"strings"
	"testing"
	"time"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client/mode"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// resolveMode parses a mode command line.
//
// Parameters:
//   - t: the test.
//   - line: the flags and arguments.
//
// Returns:
//   - mode.Request: the change.
//   - error: the error.
func resolveMode(t *testing.T, line string) (mode.Request, error) {
	t.Helper()

	set := pflag.NewFlagSet("mode", pflag.ContinueOnError)
	flags := &Mode{}
	flags.Bind(set)
	require.NoError(t, set.Parse(strings.Fields(line)))

	return flags.Resolve(set.Args())
}

// TestModeResolve covers each mode the arguments may ask for.
func TestModeResolve(t *testing.T) {
	t.Parallel()

	for line, want := range map[string]mode.Request{
		"r730xd idrac":            {Server: "r730xd", Mode: mode.ModeIDRAC, Percent: 0, For: 0},
		"r730xd idrac --for 30m":  {Server: "r730xd", Mode: mode.ModeIDRAC, Percent: 0, For: 30 * time.Minute},
		"r730xd fixed 42.5":       {Server: "r730xd", Mode: mode.ModeFixed, Percent: 42.5, For: 0},
		"r730xd fixed 0 --for 1h": {Server: "r730xd", Mode: mode.ModeFixed, Percent: 0, For: time.Hour},
		"r730xd curve":            {Server: "r730xd", Mode: mode.ModeCurve, Percent: 0, For: 0},
		"--all idrac":             {Server: "", Mode: mode.ModeIDRAC, Percent: 0, For: 0},
	} {
		got, err := resolveMode(t, line)
		require.NoError(t, err, line)
		assert.Equal(t, want, got, line)
	}
}

// TestModeResolveRefuses covers arguments that ask for no change. Each is
// an invalid setting.
func TestModeResolveRefuses(t *testing.T) {
	t.Parallel()

	for _, line := range []string{
		"r730xd", "r730xd fast", "r730xd fixed", "r730xd fixed loud", "r730xd fixed 101", "r730xd fixed -- -1",
		"r730xd fixed NaN",
		"r730xd idrac 40", "r730xd curve 40", "r730xd curve --for 1h", "r730xd idrac --for 0s",
		"--all", "--all fixed", "--all r730xd idrac", "--all idrac --for 1h",
	} {
		_, err := resolveMode(t, line)
		require.ErrorIs(t, err, config.ErrInvalidSetting, line)
	}
}
