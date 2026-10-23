// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/util"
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
// did not start says why. No servers says how to add one.
func TestWriteList(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, WriteList(&out, []rest.ServerSettings{
		{Settings: config.Server{Name: "r720", Host: "192.0.2.11", Template: "quiet", Observe: true}, Problem: "boom"},
		{Settings: current, Sealed: true, Running: true},
		{Settings: config.Server{Name: "r740", Host: "192.0.2.12", Template: "balanced"}, Sealed: true},
	}))
	assert.Equal(t, `NAME    HOST           TEMPLATE  MODE     PASSWORD  STATE
r720    192.0.2.11     quiet     observe  vault     stopped: boom
r730xd  idrac.example  quiet     control  sealed    running
r740    192.0.2.12     balanced  control  sealed    stopped
`, out.String())

	out.Reset()
	require.NoError(t, WriteList(&out, nil))
	assert.Equal(t, "gpsu has no servers. Add one with gpsu server add.\n", out.String())
}

// TestWriteSettings covers a server's settings as YAML. They decode back
// into the same settings.
func TestWriteSettings(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, WriteSettings(&out, &rest.ServerSettings{Settings: current}))
	assert.Contains(t, out.String(), "host: idrac.example\n")

	var read config.Server

	require.NoError(t, util.DecodeYAML(out.Bytes(), &read))
	assert.Equal(t, current, read)
}

// TestWriteCheck covers a test's report. The sensors gpsu reads show their
// role. One without a reading says so.
func TestWriteCheck(t *testing.T) {
	t.Parallel()

	watts := uint16(112)

	var out bytes.Buffer

	require.NoError(t, WriteCheck(&out, &rest.ServerCheck{
		PowerWatts: &watts, Address: "idrac.example", Firmware: "2.86", IPMIVersion: "2.0",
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
	require.NoError(t, WriteChanged(&out, &rest.ServerSettings{Settings: current, Problem: "no password"}))
	require.NoError(t, WriteChanged(&out, &rest.ServerSettings{Settings: current}))
	require.NoError(t, WriteRemoved(&out, "r730xd"))
	assert.Equal(t, `Added r730xd. Its controller runs.
Changed r730xd. Its controller did not start: no password
Changed r730xd. Its controller does not run.
Removed r730xd. The iDRAC controls its fans.
`, out.String())
}

// TestWriteFails covers a writer that fails. Each writer reports it.
func TestWriteFails(t *testing.T) {
	t.Parallel()

	require.ErrorIs(t, WriteList(failingWriter{}, nil), errWrite)
	require.ErrorIs(t, WriteList(failingWriter{}, []rest.ServerSettings{{Settings: current}}), errWrite)
	require.ErrorIs(t, WriteSettings(failingWriter{}, &rest.ServerSettings{Settings: current}), errWrite)
	require.ErrorIs(t, WriteCheck(failingWriter{}, &rest.ServerCheck{}), errWrite)
}
