// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/users"
)

// TestSavePreferences covers the preferences form. Saved preferences go back to
// the page. The page confirms them. A refusal shows the form again as sent with
// the reason. Any other failure is an error.
func TestSavePreferences(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleViewer)
	want := users.Preferences{
		Mode: theme.ModeDark, LightTheme: "", DarkTheme: "dracula", Temperature: users.Fahrenheit, Clock: users.Clock12,
		TimeZone:       "Europe/Berlin",
		StartDashboard: "fleet", DefaultRange: access.RangeHour, Live: false,
	}
	h.users.EXPECT().SavePreferences(mock.Anything, "viewer", want).Return(nil).Once()
	h.users.EXPECT().SavePreferences(mock.Anything, "viewer", mock.Anything).
		Return(refusal.Newf(users.ErrInvalid, "the clock must be 24h or 12h")).Once()
	h.users.EXPECT().SavePreferences(mock.Anything, "viewer", mock.Anything).Return(errors.New("gone")).Once()

	form := url.Values{
		"mode": {"dark"}, "darkTheme": {"dracula"}, "temperature": {"fahrenheit"}, "clock": {"12h"}, "timeZone": {"Europe/Berlin"},
		"startDashboard": {"fleet"}, "defaultRange": {"1h"},
	}

	reply := h.page.Post(t, "/account/preferences", form)
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/account?done=preferences", reply.Header.Get("Location"))

	form.Set("clock", "36h")
	form.Set("live", "on")

	reply = h.page.Post(t, "/account/preferences", form)
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "The preferences were not saved. The clock must be 24h or 12h.")
	assert.Contains(t, reply.Body, `value="fahrenheit" checked`, "the form shows what was sent")
	assert.Contains(t, reply.Body, `name="live" value="on" checked`)
	assert.Contains(t, reply.Body, `<option value="dracula" selected>`)

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/account/preferences", form).Status)
}

// TestOptions covers the choices of the preferences form. A role chooses its
// default range among those it may chart. A saved zone that is not a usual
// one is offered after the server's own.
func TestOptions(t *testing.T) {
	t.Parallel()

	viewer := rangeOptions(access.DefaultPolicy(auth.RoleViewer))
	require.NotEmpty(t, viewer)
	assert.Equal(t, string(access.RangeDay), viewer[len(viewer)-1].Value)

	assert.Equal(t, "Server's time zone", zoneOptions("")[0].Label)
	assert.Len(t, zoneOptions(""), len(zones)+1)
	assert.Equal(t, "Asia/Kathmandu", zoneOptions("Asia/Kathmandu")[1].Value)
	assert.Len(t, zoneOptions("UTC"), len(zones)+1, "a usual zone is not offered twice")
}
