// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package probe

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/cmd/options"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/probe"
)

// errRefused stands in for a failed login.
var errRefused = errors.New("refused")

// fakeProber returns a fixed report or error and records the configuration
// it got.
type fakeProber struct {
	// err is returned when set.
	err error

	// got is the configuration the command resolved.
	got lanplus.Config

	// report is returned when err is nil.
	report probe.Report
}

// Probe records cfg and returns the configured result.
//
// Parameters:
//   - ctx: unused.
//   - cfg: the configuration to record.
//
// Returns:
//   - probe.Report: the configured report.
//   - error: the configured error.
func (p *fakeProber) Probe(_ context.Context, cfg lanplus.Config) (probe.Report, error) {
	p.got = cfg

	return p.report, p.err
}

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
		options.EnvBMCHost:     "idrac.example",
		options.EnvBMCUsername: "gpsu",
		options.EnvBMCPassword: "calvin",
	}[key]

	return value, ok
}

// TestProbeCommand covers the resolved settings reaching the prober and the
// rendered report reaching stdout.
func TestProbeCommand(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	report := probe.Report{
		Power: nil, Address: "idrac.example", Sensors: nil, Device: ipmi.DeviceID{},
		CipherSuite: 17, Privilege: ipmi.PrivilegeAdministrator,
	}
	prober := &fakeProber{err: nil, got: lanplus.Config{}, report: report}

	command := NewCommand(t.Context(), &out, prober, env, nil)
	command.SetArgs([]string{"--host", "other.example"})

	require.NoError(t, command.ExecuteContext(t.Context()))

	assert.Equal(t, "other.example", prober.got.Address)
	assert.Equal(t, "calvin", prober.got.Password.Reveal())
	assert.Equal(t, probe.Render(report), out.String())
}

// TestProbeCommandErrors covers an invalid setting, which never reaches the
// prober, and a failed probe, which names the BMC.
func TestProbeCommandErrors(t *testing.T) {
	t.Parallel()

	prober := &fakeProber{err: errRefused, got: lanplus.Config{}, report: probe.Report{}}

	command := NewCommand(t.Context(), &bytes.Buffer{}, prober, env, nil)
	command.SetArgs([]string{"--timeout", "-1s"})
	command.SilenceErrors, command.SilenceUsage = true, true
	require.ErrorIs(t, command.ExecuteContext(t.Context()), options.ErrInvalidSetting)
	assert.Empty(t, prober.got.Address)

	command = NewCommand(t.Context(), &bytes.Buffer{}, prober, env, nil)
	command.SetArgs(nil)
	command.SilenceErrors, command.SilenceUsage = true, true

	err := command.ExecuteContext(t.Context())
	require.ErrorIs(t, err, errRefused)
	assert.Contains(t, err.Error(), "probe idrac.example")
}
