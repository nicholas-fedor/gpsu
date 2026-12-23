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

// TestControl covers how the sidebar and the fan control widget say who
// controls the fans in every state.
func TestControl(t *testing.T) {
	t.Parallel()

	percent := uint8(12)
	expires := time.Date(2026, time.October, 21, 14, 30, 0, 0, time.Local)

	for name, test := range map[string]struct {
		sample   *control.Sample
		override *control.Override
		short    string
		tone     ui.Tone
	}{
		"waiting":    {nil, nil, "…", ui.ToneNormal},
		"unreadable": {&control.Sample{ReadErr: errors.New("timeout")}, nil, "no data", ui.ToneCritical},
		"passive":    {&control.Sample{Passive: true}, nil, "passive", ui.ToneWarn},
		"idrac":      {&control.Sample{Mode: control.ModeAuto, Command: control.Command{Reason: "inlet"}}, nil, "iDRAC", ui.ToneWarn},
		"curve": {
			&control.Sample{Mode: control.ModeManual, Command: control.Command{Mode: control.ModeManual, Percent: percent}},
			nil, "12%", ui.ToneNormal,
		},
		"maximum": {
			&control.Sample{Mode: control.ModeManual, Command: control.Command{
				Reason: control.ReasonControlTemp, Mode: control.ModeManual, Percent: 100,
			}},
			nil, "max", ui.ToneCritical,
		},
		"fixed override": {&control.Sample{Mode: control.ModeManual}, &control.Override{
			Expires: expires, Kind: control.OverrideFixed, Percent: 40,
		}, "40% ovr", ui.ToneInfo},
		"hand-off override": {&control.Sample{Mode: control.ModeAuto}, &control.Override{
			Expires: expires, Kind: control.OverrideAuto,
		}, "iDRAC", ui.ToneInfo},
	} {
		overrides := mocks.NewMockOverrides(t)
		overrides.EXPECT().Get("r730xd").Return(test.override)

		hub := live.New([]live.Server{{Name: "r730xd"}})
		if test.sample != nil {
			hub.Record("r730xd", test.sample)
		}

		state := New(Deps{Overrides: overrides, Live: hub}).Control("r730xd")
		assert.Equal(t, test.short, state.Short, name)
		assert.Equal(t, test.tone, state.Tone, name)
		assert.NotEmpty(t, state.Label, name)
	}

	assert.Equal(t, "The iDRAC runs the fans.", handoffDetail(""))
	assert.Equal(t, "Handed off because the inlet temperature passed its limit.", handoffDetail(control.ReasonInlet))
	assert.Equal(t, "Handed off because no CPU temperature was read.", handoffDetail(control.ReasonNoCPU))
	assert.Equal(t, "Handed off because the sensors couldn't be read.", handoffDetail(control.ReasonReadFailed))
	assert.Equal(t, "Full speed because the control temperature passed its limit.", hotDetail(control.ReasonControlTemp))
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
