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
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/users"
)

// TestOverviewPicks covers which dashboard the Overview draws: the one
// named, the user's start dashboard, or the first, with a named one the user
// cannot see refused.
func TestOverviewPicks(t *testing.T) {
	t.Parallel()

	first := dashboards.Dashboard{ID: "first", Name: "First", Layout: dashboards.Layout{}, Editable: true}
	shared := dashboards.Dashboard{ID: "fleet", Name: "Fleet", Owner: "nick", Shared: true, Layout: dashboards.Layout{}}

	h := newHarness(t, auth.RoleViewer)
	h.boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{first, shared}, nil)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "").Return(dashboards.Dashboard{}, dashboards.ErrNotFound)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "fleet").Return(shared, nil)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "gone").Return(dashboards.Dashboard{}, dashboards.ErrNotFound)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "broken").Return(dashboards.Dashboard{}, errors.New("gone"))
	h.users.EXPECT().Get(mock.Anything, "nick").Return(users.User{Name: "Nick Fedor"}, nil)

	code, body := h.get(t, "/")
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `href="/dashboards/first" class="rounded-md px-3 py-1.5 font-medium bg-surface`)

	code, body = h.get(t, "/dashboards/fleet")
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Shared by Nick Fedor")

	code, _ = h.get(t, "/dashboards/gone")
	assert.Equal(t, http.StatusNotFound, code)

	code, _ = h.get(t, "/dashboards/broken")
	assert.Equal(t, http.StatusInternalServerError, code)
}

// TestLocationOf covers the time zone of a page: the user's, or the
// server's when they follow their browser or name one that no longer loads.
func TestLocationOf(t *testing.T) {
	t.Parallel()

	view := page{preferences: users.DefaultPreferences(), shell: emptyShell(), caller: users.Caller{}}
	assert.Equal(t, time.Local, locationOf(&view))

	view.preferences.TimeZone = "Europe/Berlin"
	assert.Equal(t, "Europe/Berlin", locationOf(&view).String())

	view.preferences.TimeZone = "Mars/Olympus"
	assert.Equal(t, time.Local, locationOf(&view))
}
