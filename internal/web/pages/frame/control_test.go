// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package frame

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// errRefused is a request the iDRAC refused.
var errRefused = errors.New("refused")

// TestControl covers how the sidebar and the fan control widget say who
// controls the fans in every state. After a failed command they name what the
// fans were last set to. They never say that the command took effect.
func TestControl(t *testing.T) {
	t.Parallel()

	expires := time.Date(2026, time.October, 21, 14, 30, 0, 0, time.Local)

	for name, test := range map[string]struct {
		sample   *control.Sample
		override *control.Override
		short    string
		detail   string
		tone     ui.Tone
	}{
		"waiting": {nil, nil, "…", "No readings yet.", ui.ToneNormal},
		"unreadable": {
			&control.Sample{Mode: control.ModeAuto, ReadErr: errors.New("timeout")}, nil,
			"no data", "The iDRAC runs the fans until readings return.", ui.ToneCritical,
		},
		"unreadable without a handoff": {
			&control.Sample{Mode: control.ModeManual, Percent: 25, ReadErr: errRefused, SendErr: errRefused, Unsettled: true}, nil,
			"no data", "gpsu couldn't hand off to the iDRAC. The fans were last set to 25%.", ui.ToneCritical,
		},
		"passive": {
			&control.Sample{Passive: true}, nil,
			"passive", "gpsu records fan speeds but doesn't change them.", ui.ToneWarn,
		},
		"idrac": {
			&control.Sample{Mode: control.ModeAuto, Command: control.Command{Reason: control.ReasonInlet}}, nil,
			"iDRAC", "Handed off because the inlet temperature passed its limit.", ui.ToneWarn,
		},
		"curve": {&control.Sample{Mode: control.ModeManual, Percent: 12}, nil, "12%", "", ui.ToneNormal},
		"maximum": {
			&control.Sample{
				Mode: control.ModeManual, Percent: 100, Command: control.Command{Reason: control.ReasonControlTemp},
			}, nil,
			"max", "Full speed because the control temperature passed its limit.", ui.ToneCritical,
		},
		"failed speed": {
			&control.Sample{
				Mode: control.ModeManual, Percent: 25, SendErr: errRefused, Unsettled: true,
				Command: control.Command{Reason: control.ReasonControlTemp, Mode: control.ModeManual, Percent: 100},
			}, nil,
			"failed", "The last fan command failed. The fans were last set to 25%.", ui.ToneCritical,
		},
		"failed return from the iDRAC": {
			&control.Sample{Mode: control.ModeAuto, SendErr: errRefused, Unsettled: true}, nil,
			"failed", "The last fan command failed. The fans were last on iDRAC auto.", ui.ToneCritical,
		},
		"failed first command": {
			&control.Sample{Mode: control.ModeUnknown, SendErr: errRefused, Unsettled: true}, nil,
			"failed", "The last fan command failed.", ui.ToneCritical,
		},
		"failed resend": {
			&control.Sample{Mode: control.ModeManual, Percent: 25, SendErr: errRefused}, nil,
			"failed", "The last fan command failed. The fans were last set to 25%.", ui.ToneCritical,
		},
		"fixed override": {&control.Sample{Mode: control.ModeManual}, &control.Override{
			Expires: expires, Kind: control.OverrideFixed, Percent: 40,
		}, "40% ovr", "Ends 14:30.", ui.ToneInfo},
		"hand-off override": {&control.Sample{Mode: control.ModeAuto}, &control.Override{
			Expires: expires, Kind: control.OverrideAuto,
		}, "iDRAC", "Ends 14:30.", ui.ToneInfo},
	} {
		overrides := mocks.NewMockOverrides(t)
		overrides.EXPECT().Get("r730xd").Return(test.override)

		hub := live.New([]live.Server{{Name: "r730xd"}})
		if test.sample != nil {
			hub.Record("r730xd", test.sample)
		}

		state := New(Deps{Overrides: overrides, Live: hub}).Control("r730xd")
		assert.Equal(t, test.short, state.Short, name)
		assert.Equal(t, test.detail, state.Detail, name)
		assert.Equal(t, test.tone, state.Tone, name)
		assert.NotEmpty(t, state.Label, name)
	}

	assert.Equal(t, "The iDRAC runs the fans.", handoffDetail(""))
	assert.Equal(t, "Handed off because no CPU temperature was read.", handoffDetail(control.ReasonNoCPU))
	assert.Equal(t, "Handed off because the sensors couldn't be read.", handoffDetail(control.ReasonReadFailed))
}

// TestControlViews covers the sidebar entry and the control view built from
// one state.
func TestControlViews(t *testing.T) {
	t.Parallel()

	state := Control{Short: "12%", Label: "Curve · 12%", Detail: "", Tone: ui.ToneNormal}

	nav := state.Nav("r730xd")
	assert.Equal(t, "r730xd", nav.Name)
	assert.Equal(t, "12%", nav.Status)

	view := state.View("r730xd")
	assert.Equal(t, "r730xd", view.Server)
	assert.Equal(t, "Curve · 12%", view.Label)
	assert.Equal(t, ui.ToneNormal, view.Tone)
}
