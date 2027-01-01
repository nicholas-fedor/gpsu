// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// failingWriter fails every write.
type failingWriter struct{}

// errWrite is the failingWriter's error.
var errWrite = errors.New("disk full")

// Write fails.
//
// Returns:
//   - int: always 0.
//   - error: always errWrite.
func (failingWriter) Write([]byte) (int, error) {
	return 0, errWrite
}

// TestWriteList covers the table of servers. Each row says how the server is
// controlled, where its password lives, and whether it runs. A server that
// did not start says why. So does one that runs from its earlier settings. No
// servers says how to add one.
func TestWriteList(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, WriteList(&out, []rest.ServerSettings{
		{Settings: config.Server{Name: "r720", Host: "192.0.2.11", Template: "quiet", Passive: true}, Problem: "boom"},
		{Settings: current, Sealed: true, Running: true},
		{Settings: config.Server{Name: "r740", Host: "192.0.2.12", Template: "balanced"}, Sealed: true},
		{Settings: config.Server{Name: "r750", Host: "192.0.2.13", Template: "quiet"}, Running: true, Problem: "earlier"},
	}))
	assert.Equal(t, `NAME    HOST           TEMPLATE  MODE     PASSWORD  STATE
r720    192.0.2.11     quiet     passive  vault     stopped: boom
r730xd  idrac.example  quiet     active   seal key  running
r740    192.0.2.12     balanced  active   seal key  stopped
r750    192.0.2.13     quiet     active   vault     running: earlier
`, out.String())

	out.Reset()
	require.NoError(t, WriteList(&out, nil))
	assert.Equal(t, "gpsu has no servers. Add one with gpsu server add.\n", out.String())
}

// TestWriteSettings covers every setting of a server. A setting at its
// default says so. A setting of its own shows its value. A password in Vault
// shows its key. The password itself never shows.
func TestWriteSettings(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, WriteSettings(&out, &rest.ServerSettings{
		Settings: current, Sealed: true, Running: true, PCIeCooling: new(false),
	}))
	assert.Equal(t, `name                 r730xd
state                running
host                 idrac.example
username             gpsu
password             encrypted with the seal key
template             quiet
mode                 active
privilege            administrator (default)
hysteresis           1 °C
interval             5s (default)
timeout              2s (default)
cipher-suites        17,3 (default)
pcie-cooling         unchanged (default) · current: disabled
anticipation         off (default)
anticipation-ramp    4 points per 10 W (default)
anticipation-lead    1m (default)
inlet-hold           off (default)
inlet-hold-time      30m (default)
min-percent          10% (default)
max-percent          100% (default)
max-fall-per-minute  30% (default)
reassert-every       1m (default)
handoff-hold         2m (default)
handoff-after        1m (default)
return-margin        3 °C (default)
cpu-sensor           entity=3 (default)
inlet-sensor         name=Inlet Temp (default)
exhaust-sensor       name=Exhaust Temp (default)
`, out.String())

	number, entity := uint8(14), uint8(3)
	own := config.Server{
		Name: "lab", Host: "192.0.2.10", Username: "root", Template: "balanced", Privilege: "user", Passive: true,
		PasswordVault: &config.VaultSecret{Mount: "kv", Path: "gpsu/lab", Key: "password"},
		Interval:      new(90 * time.Second), Timeout: new(5 * time.Second), CipherSuites: []uint8{3},
		Limits:       config.LimitOverrides{MinPercent: new(15.0), HandoffHold: new(time.Hour)},
		Anticipation: config.AnticipationSettings{Trial: "alternate", Ramp: new(6.0), Lead: nil},
		InletHold:    config.InletHoldSettings{Trial: "record", Hold: new(10 * time.Minute)},
		Sensors: &control.Sensors{
			CPUs:  []control.Selector{{Number: &number}, {Entity: &entity, Instance: new(uint8(2))}},
			Inlet: control.Selector{Name: "Ambient"},
		},
	}

	out.Reset()
	require.NoError(t, WriteSettings(&out, &rest.ServerSettings{Settings: own, Problem: "refused"}))

	for _, row := range []string{
		"state                stopped: refused\n", "password             Vault kv/gpsu/lab#password\n",
		"mode                 passive\n", "privilege            user\n", "hysteresis           the template's\n",
		"interval             1m30s\n", "timeout              5s\n", "cipher-suites        3\n",
		"min-percent          15%\n", "handoff-hold         1h\n", "max-percent          100% (default)\n",
		"cpu-sensor           number=14 · entity=3,instance=2\n", "inlet-sensor         name=Ambient\n",
		"exhaust-sensor       none\n", "anticipation         alternate\n", "anticipation-ramp    6 points per 10 W\n",
		"anticipation-lead    1m (default)\n", "inlet-hold           record\n", "inlet-hold-time      10m\n",
	} {
		assert.Contains(t, out.String(), row)
	}
}

// TestWriteCheck covers a test's report. The sensors gpsu reads show their
// role. One without a reading says so.
func TestWriteCheck(t *testing.T) {
	t.Parallel()

	watts := uint16(112)

	var out bytes.Buffer

	require.NoError(t, WriteCheck(&out, &rest.ServerCheck{
		PowerWatts: &watts, PCIeCooling: new(true), Address: "idrac.example", Firmware: "2.86", IPMIVersion: "2.0",
		Sensors: []rest.CheckedSensor{
			{Name: "Inlet Temp", Role: "inlet", Unit: "degrees C", Value: 22, Number: 4, Valid: true},
			{Name: "Exhaust Temp", Role: "exhaust", Unit: "degrees C", Number: 1},
			{Name: "Fan1 RPM", Unit: "RPM", Value: 3600, Number: 0x30, Valid: true},
		},
	}))
	assert.Equal(t, `BMC           idrac.example
Firmware      2.86
IPMI version  2.0
Power         112 W
PCIe cooling  enabled

NUMBER  NAME          ROLE     READING
0x04    Inlet Temp    inlet    22 degrees C
0x01    Exhaust Temp  exhaust  unavailable
0x30    Fan1 RPM      -        3600 RPM
`, out.String())
}

// TestWriteChanges covers what adding, changing, and removing a server say.
func TestWriteChanges(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, WriteAdded(&out, &rest.ServerSettings{Settings: current, Running: true}))
	require.NoError(t, WriteChanged(&out, &rest.ServerSettings{Settings: current, Problem: "Its template doesn't exist. Edit it to choose another."}))
	require.NoError(t, WriteChanged(&out, &rest.ServerSettings{Settings: current}))
	require.NoError(t, WriteRemoved(&out, "r730xd"))
	assert.Equal(t, `Added r730xd. Fan control runs.
Changed r730xd. Fan control didn't start. Its template doesn't exist. Edit it to choose another.
Changed r730xd. Fan control isn't running.
Removed r730xd. The iDRAC controls its fans.
`, out.String())
}

// TestWriteFails covers a writer that fails. Each writer reports it.
func TestWriteFails(t *testing.T) {
	t.Parallel()

	require.ErrorIs(t, WriteList(failingWriter{}, nil), errWrite)
	require.ErrorIs(t, WriteList(failingWriter{}, []rest.ServerSettings{{Settings: current}}), errWrite)
	require.ErrorIs(t, WriteSettings(failingWriter{}, &rest.ServerSettings{Settings: current}), errWrite)
	require.ErrorIs(t, WriteChanged(failingWriter{}, &rest.ServerSettings{Settings: current}), errWrite)
	require.ErrorIs(t, WriteCheck(failingWriter{}, &rest.ServerCheck{}), errWrite)
}
