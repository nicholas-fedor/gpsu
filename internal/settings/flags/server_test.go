// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"testing"
	"time"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	serverClient "github.com/nicholas-fedor/gpsu/internal/client/server"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// resolveServerFlags binds the server flags to a fresh flag set and parses
// args.
//
// Parameters:
//   - t: the test.
//   - args: the command-line flags.
//
// Returns:
//   - serverClient.Edits: the edits.
//   - error: the resolution error.
func resolveServerFlags(t *testing.T, args []string) (serverClient.Edits, error) {
	t.Helper()

	set := pflag.NewFlagSet("server", pflag.ContinueOnError)
	serverFlags := &Server{}
	serverFlags.Bind(set)
	serverFlags.BindPassword(set)
	require.NoError(t, set.Parse(args))

	return serverFlags.Resolve()
}

// TestServerResolve covers the edits the flags make. A flag left out edits
// nothing. A flag passed edits its setting even to its zero value.
func TestServerResolve(t *testing.T) {
	t.Parallel()

	edits, err := resolveServerFlags(t, nil)
	require.NoError(t, err)
	assert.Equal(t, serverClient.Edits{}, edits)

	edits, err = resolveServerFlags(t, []string{
		"--host", "192.0.2.10", "--username", "gpsu", "--template", "quiet", "--privilege", "user",
		"--hysteresis", "0", "--passive=false", "--password-vault", "gpsu/r730xd#password", "--password",
		"--interval", "10s", "--timeout", "default", "--cipher-suites", "17", "--min-percent", "15",
		"--max-percent", "default", "--max-fall-per-minute", "20", "--reassert-every", "30s",
		"--handoff-hold", "5m", "--handoff-after", "0s", "--return-margin", "2", "--pcie-cooling", "unchanged",
		"--anticipation", "alternate", "--anticipation-ramp", "6", "--anticipation-lead", "default",
		"--inlet-hold", "default", "--inlet-hold-time", "10m",
	})
	require.NoError(t, err)

	host, username, template, privilege, passive := "192.0.2.10", "gpsu", "quiet", "user", false
	assert.Equal(t, serverClient.Edits{
		Host: &host, Username: &username, Template: &template, Privilege: &privilege, Passive: &passive,
		PCIeCooling:   new(""),
		PasswordVault: &config.VaultSecret{Mount: "", Path: "gpsu/r730xd", Key: "password"},
		Hysteresis:    &serverClient.Value[float64]{Set: new(0.0)},
		Interval:      &serverClient.Value[time.Duration]{Set: new(10 * time.Second)},
		Timeout:       &serverClient.Value[time.Duration]{Set: nil},
		CipherSuites:  &serverClient.Value[[]uint8]{Set: &[]uint8{17}},
		Limits: serverClient.LimitEdits{
			ReassertEvery:    &serverClient.Value[time.Duration]{Set: new(30 * time.Second)},
			HandoffHold:      &serverClient.Value[time.Duration]{Set: new(5 * time.Minute)},
			HandoffAfter:     &serverClient.Value[time.Duration]{Set: new(time.Duration(0))},
			MinPercent:       &serverClient.Value[float64]{Set: new(15.0)},
			MaxPercent:       &serverClient.Value[float64]{Set: nil},
			MaxFallPerMinute: &serverClient.Value[float64]{Set: new(20.0)},
			ReturnMargin:     &serverClient.Value[float64]{Set: new(2.0)},
		},
		Anticipation: serverClient.AnticipationEdits{
			Trial: new("alternate"), Ramp: &serverClient.Value[float64]{Set: new(6.0)},
			Lead: &serverClient.Value[time.Duration]{Set: nil},
		},
		InletHold: serverClient.InletHoldEdits{
			Trial: new("off"), Hold: &serverClient.Value[time.Duration]{Set: new(10 * time.Minute)},
		},
		NewPassword: true,
	}, edits)
}

// TestServerResolveSensors covers the sensor selectors. CPU selectors
// repeat. "none" reads no sensor. --default-sensors returns them all to the
// defaults first.
func TestServerResolveSensors(t *testing.T) {
	t.Parallel()

	edits, err := resolveServerFlags(t, []string{
		"--cpu-sensor", "number=14", "--cpu-sensor", "entity=3,instance=2", "--inlet-sensor", "name=Ambient",
		"--exhaust-sensor", "none", "--default-sensors",
	})
	require.NoError(t, err)

	number, entity, instance := uint8(14), uint8(3), uint8(2)
	assert.Equal(t, serverClient.SensorEdits{
		CPUs:     []control.Selector{{Number: &number}, {Entity: &entity, Instance: &instance}},
		Inlet:    &control.Selector{Name: "Ambient"},
		Exhaust:  &control.Selector{},
		Defaults: true,
	}, edits.Sensors)
}

// TestServerResolveInvalid covers values that do not parse. Each is an
// invalid setting. A Vault key under a mount of its own parses. An unbound
// flag set edits nothing.
func TestServerResolveInvalid(t *testing.T) {
	t.Parallel()

	edits, err := resolveServerFlags(t, []string{"--password-vault", "kv:gpsu/r730xd#password"})
	require.NoError(t, err)
	assert.Equal(t, &config.VaultSecret{Mount: "kv", Path: "gpsu/r730xd", Key: "password"}, edits.PasswordVault)

	for _, args := range [][]string{
		{"--password-vault", "gpsu/r730xd"},
		{"--password-vault", "#password"},
		{"--password-vault", "kv:#password"},
		{"--interval", "soon"},
		{"--min-percent", "low"},
		{"--min-percent", "NaN"},
		{"--cipher-suites", "1"},
		{"--cpu-sensor", "color=red"},
		{"--inlet-sensor", "number=300"},
		{"--anticipation-ramp", "lots"},
		{"--inlet-hold-time", "a while"},
	} {
		_, err = resolveServerFlags(t, args)
		require.ErrorIs(t, err, config.ErrInvalidSetting, "%+v", args)
	}

	edits, err = (&Server{}).Resolve()
	require.NoError(t, err)
	assert.Equal(t, serverClient.Edits{}, edits)
}
