// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package probe

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/probe"
	"github.com/nicholas-fedor/gpsu/internal/probe/mocks"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// errRefused stands in for a failed login.
var errRefused = errors.New("refused")

// env is the environment the command tests resolve against.
//
// Parameters:
//   - key: the variable name.
//
// Returns:
//   - string: the value.
//   - bool: whether it is set.
func env(key string) (string, bool) {
	value, ok := map[string]string{
		config.EnvBMCHost:     "idrac.example",
		config.EnvBMCUsername: "gpsu",
		config.EnvBMCPassword: "calvin",
	}[key]

	return value, ok
}

// TestProbeCommand covers the resolved settings reaching the prober, with the
// flag winning over the environment. The rendered report reaches stdout.
func TestProbeCommand(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	report := probe.Report{
		Power: nil, Address: "other.example", Sensors: nil, Device: ipmi.DeviceID{},
		CipherSuite: 17, Privilege: ipmi.PrivilegeAdministrator,
	}

	prober := mocks.NewMockProber(t)
	prober.EXPECT().
		Probe(mock.Anything, mock.MatchedBy(func(cfg lanplus.Config) bool {
			password, err := cfg.Password.Resolve(t.Context())

			return err == nil && cfg.Address == "other.example" && password.Reveal() == "calvin"
		})).
		Return(report, nil)

	command := NewCommand(t.Context(), &out, prober, env, nil)
	command.SetArgs([]string{"--host", "other.example"})

	require.NoError(t, command.ExecuteContext(t.Context()))
	assert.Equal(t, probe.Render(report), out.String())
}

// TestProbeCommandInvalidSetting covers a setting that fails validation: the
// prober is never called and the error exits with code 2.
func TestProbeCommandInvalidSetting(t *testing.T) {
	t.Parallel()

	command := NewCommand(t.Context(), &bytes.Buffer{}, mocks.NewMockProber(t), env, nil)
	command.SetArgs([]string{"--timeout", "-1s"})
	command.SilenceErrors, command.SilenceUsage = true, true

	require.ErrorIs(t, command.ExecuteContext(t.Context()), config.ErrInvalidSetting)
}

// TestProbeCommandFailure covers a failed probe, whose error names the BMC.
func TestProbeCommandFailure(t *testing.T) {
	t.Parallel()

	prober := mocks.NewMockProber(t)
	prober.EXPECT().Probe(mock.Anything, mock.Anything).Return(probe.Report{}, errRefused)

	command := NewCommand(t.Context(), &bytes.Buffer{}, prober, env, nil)
	command.SetArgs(nil)
	command.SilenceErrors, command.SilenceUsage = true, true

	err := command.ExecuteContext(t.Context())
	require.ErrorIs(t, err, errRefused)
	assert.Contains(t, err.Error(), "probe idrac.example")
}
