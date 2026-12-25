// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// now is when the reports in the tests were read.
var now = time.Date(2026, time.October, 22, 12, 0, 0, 0, time.Local)

// sampled returns a server with a sample from 4 seconds before now. Its
// hottest CPU reads 61 °C and its inlet 22 °C. Its fans average 3600 rpm.
//
// Parameters:
//   - name: the server's name.
//   - mode: who controls the fans.
//
// Returns:
//   - rest.ServerStatus: the server.
func sampled(name string, mode control.Mode) rest.ServerStatus {
	percent, watts := uint8(12), uint16(210)

	return rest.ServerStatus{
		Server: live.Server{Name: name, IntervalSeconds: 10, Passive: false},
		Latest: &live.Sample{
			Time: now.Add(-4 * time.Second), Server: name, Mode: mode, CommandPercent: &percent, PowerWatts: &watts,
			Temperatures: []live.Temperature{
				{Name: "CPU1", Role: control.RoleCPU, Celsius: 55},
				{Name: "CPU2", Role: control.RoleCPU, Celsius: 61},
				{Name: "Inlet", Role: control.RoleInlet, Celsius: 22},
			},
			Fans: []live.Fan{{Name: "Fan1", RPM: 3500}, {Name: "Fan2", RPM: 3700}},
		},
		Override: nil,
	}
}

// failing is a writer that always fails.
type failing struct{}

// Write fails.
//
// Returns:
//   - int: 0.
//   - error: always.
func (failing) Write([]byte) (int, error) {
	return 0, errors.New("closed")
}

// TestWrite covers the status table. A row shows who controls the fans and
// the latest readings. A server without a sample shows dashes. Each column
// lines up under its header.
func TestWrite(t *testing.T) {
	t.Parallel()

	quiet := rest.ServerStatus{Server: live.Server{Name: "r720", IntervalSeconds: 10}, Latest: nil, Override: nil}

	var out bytes.Buffer
	require.NoError(t, Write(&out, Report{At: now, Servers: []rest.ServerStatus{
		sampled("r730xd", control.ModeManual), quiet,
	}}))

	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	require.Len(t, lines, 3)
	assert.Equal(t, []string{"SERVER", "CONTROL", "CPU", "INLET", "FANS", "POWER", "AGE"}, strings.Fields(lines[0]))
	assert.Equal(t, strings.Index(lines[0], "CPU"), strings.Index(lines[1], "61 °C"))
	assert.Contains(t, lines[1], "curve 12%")
	assert.Contains(t, lines[1], "22 °C")
	assert.Contains(t, lines[1], "3600 rpm")
	assert.Contains(t, lines[1], "210 W")
	assert.Contains(t, lines[1], "4s")
	assert.Equal(t, []string{"r720", "waiting", "-", "-", "-", "-", "-"}, strings.Fields(lines[2]))

	require.Error(t, Write(failing{}, Report{At: now, Servers: nil}))
}

// TestControlOf covers how each controller reads in the table.
func TestControlOf(t *testing.T) {
	t.Parallel()

	expires := now.Add(time.Hour)
	auto := sampled("a", control.ModeManual)
	auto.Override = &control.Override{Expires: expires, Actor: "nick", Kind: control.OverrideAuto, Percent: 0}
	fixed := sampled("b", control.ModeManual)
	fixed.Override = &control.Override{Expires: expires, Actor: "nick", Kind: control.OverrideFixed, Percent: 40}
	due := sampled("due", control.ModeManual)
	due.Server.Passive, due.Server.HandoffDue = true, true
	handed := sampled("c", control.ModeAuto)
	handed.Latest.Reason = "inlet too hot"
	unread := sampled("d", control.ModeAuto)
	unread.Latest.ReadError = "timeout"
	watched := sampled("e", control.ModeManual)
	watched.Latest.Passive = true
	idrac := sampled("f", control.ModeAuto)
	maximum := sampled("g", control.ModeManual)
	maximum.Latest.Reason = control.ReasonControlTemp
	refused := sampled("h", control.ModeManual)
	refused.Latest.SendError = "refused"
	taken := sampled("i", control.ModeAuto)
	taken.Latest.SendError, taken.Latest.Unsettled = "refused", true
	first := sampled("j", control.ModeUnknown)
	first.Latest.SendError, first.Latest.Unsettled = "refused", true
	unreachable := sampled("k", control.ModeManual)
	unreachable.Latest.ReadError, unreachable.Latest.Unsettled = "timeout", true
	never := sampled("l", control.ModeUnknown)
	never.Latest.ReadError, never.Latest.Unsettled = "timeout", true

	for want, server := range map[string]rest.ServerStatus{
		"override iDRAC until 13:00": auto, "override 40% until 13:00": fixed, "iDRAC, inlet too hot": handed,
		"no readings, iDRAC": unread, "passive": watched, "iDRAC": idrac,
		"maximum 12%, control_temperature": maximum, "command failed, last 12%": refused,
		"command failed, last iDRAC": taken, "command failed": first, "no readings, handoff failed, last 12%": unreachable,
		"no readings, handoff failed": never, "passive, handoff failed": due,
	} {
		assert.Equal(t, want, controlOf(&server), want)
	}
}

// TestCells covers cells without a reading.
func TestCells(t *testing.T) {
	t.Parallel()

	empty := &live.Sample{}

	assert.Equal(t, none, fansOf(empty))
	assert.Equal(t, none, hottest(empty, control.RoleCPU))
	assert.Equal(t, none, powerOf(empty))
}
