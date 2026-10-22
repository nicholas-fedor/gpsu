// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package pages

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// TestControlOf covers how the sidebar and the fan control widget say who
// controls the fans, in every state.
func TestControlOf(t *testing.T) {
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
		"observe":    {&control.Sample{Observe: true}, nil, "observe", ui.ToneWarn},
		"idrac":      {&control.Sample{Mode: control.ModeAuto, Command: control.Command{Reason: "inlet"}}, nil, "iDRAC", ui.ToneWarn},
		"curve": {
			&control.Sample{Mode: control.ModeManual, Command: control.Command{Mode: control.ModeManual, Percent: percent}},
			nil, "12%", ui.ToneNormal,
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

		state := New(Deps{Overrides: overrides, Live: hub}).controlOf("r730xd")
		assert.Equal(t, test.short, state.short, name)
		assert.Equal(t, test.tone, state.tone, name)
		assert.NotEmpty(t, state.label, name)
	}

	assert.Equal(t, "The iDRAC controls the fans.", handoffDetail(""))
	assert.Equal(t, "Handed off: inlet.", handoffDetail("inlet"))
}

// TestPageOfTheme covers the page's theme from the user's preference. The
// system theme follows the device, and any other is the user's. A failure to
// read the preferences is answered.
func TestPageOfTheme(t *testing.T) {
	t.Parallel()

	builtIn := dashboards.Dashboard{ID: dashboards.DefaultID, Name: "Overview", Layout: dashboards.Layout{}}

	for theme, want := range map[users.Theme]string{users.ThemeSystem: "", users.ThemeDark: `data-theme="dark"`} {
		h := newHarness(t, auth.RoleViewer)
		h.users.ExpectedCalls = nil
		preferences := users.DefaultPreferences()
		preferences.Theme = theme
		h.users.EXPECT().Preferences(mock.Anything, "viewer").Return(preferences, nil)
		h.boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{builtIn}, nil)
		h.boards.EXPECT().Get(mock.Anything, mock.Anything, mock.Anything).Return(builtIn, nil)

		code, body := h.get(t, "/")
		assert.Equal(t, http.StatusOK, code)

		if want == "" {
			assert.NotContains(t, body, "data-theme", "%+v", theme)
		} else {
			assert.Contains(t, body, want, "%+v", theme)
		}
	}

	failing := newHarness(t, auth.RoleOperator)
	failing.users.ExpectedCalls = nil
	failing.users.EXPECT().Preferences(mock.Anything, "operator").Return(users.Preferences{}, errors.New("database gone"))

	code, _ := failing.get(t, "/")
	assert.Equal(t, http.StatusInternalServerError, code)
}
