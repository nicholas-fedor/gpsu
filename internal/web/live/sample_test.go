// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package live

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
)

// TestSampleOf covers converting a sample. Values are present only when read.
// Errors become text. The speed is present only in manual mode. It is the last
// one the iDRAC confirmed, not one that failed.
func TestSampleOf(t *testing.T) {
	t.Parallel()

	read := sampleOf("r730xd", &control.Sample{
		Time: time.Unix(0, 0), Mode: control.ModeManual, Percent: 12, Unsettled: true,
		SendErr:  errors.New("refused"),
		Power:    &dcmi.PowerReading{Current: 112, Minimum: 0, Maximum: 0, Average: 0, Period: 0, Active: true},
		Command:  control.Command{Reason: "", Mode: control.ModeManual, Percent: 100, Send: true},
		Decision: control.Decision{Reason: "", ControlTemp: 56, Percent: 11, Handoff: false},
		Temperatures: []control.Temperature{
			{Name: "Temp", Role: control.RoleCPU, Celsius: 40, Number: 14},
		},
		Fans: []control.Fan{{Name: "Fan1", RPM: 3600}},
	})
	require.NotNil(t, read.ControlTemp)
	require.NotNil(t, read.CommandPercent)
	assert.Equal(t, uint8(12), *read.CommandPercent)
	assert.True(t, read.Unsettled)
	require.NotNil(t, read.PowerWatts)
	assert.Equal(t, uint16(112), *read.PowerWatts)
	assert.Equal(t, "refused", read.SendError)
	assert.Equal(t, []Temperature{{Name: "Temp", Role: control.RoleCPU, Celsius: 40, Number: 14}}, read.Temperatures)
	assert.Equal(t, []Fan{{Name: "Fan1", RPM: 3600}}, read.Fans)

	failed := sampleOf("r730xd", &control.Sample{
		Time: time.Unix(0, 0), Mode: control.ModeAuto, ReadErr: errors.New("timed out"),
		Command: control.Command{Reason: control.ReasonReadFailed, Mode: control.ModeAuto, Percent: 0, Send: true},
	})
	assert.Nil(t, failed.ControlTemp)
	assert.Nil(t, failed.CommandPercent)
	assert.False(t, failed.Unsettled)
	assert.Equal(t, "timed out", failed.ReadError)
	assert.Equal(t, control.ReasonReadFailed, failed.Reason)
}
