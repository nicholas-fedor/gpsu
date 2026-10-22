// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/overview/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
)

// fixture is the Overview behind a harness, over mocks of what it consumes.
type fixture struct {
	// page signs requests in and holds the frame.
	page *pagetest.Harness

	// boards is the dashboards.
	boards *mocks.MockDashboards

	// users reads owners' names.
	users *mocks.MockUsers
}

// newFixture returns the Overview for a caller of a role.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T, role auth.Role) *fixture {
	t.Helper()

	h := &fixture{page: pagetest.New(t, role), boards: mocks.NewMockDashboards(t), users: mocks.NewMockUsers(t)}

	New(Deps{
		Frame: h.page.Frame, Users: h.users, Dashboards: h.boards,
		Widgets: widgets.Deps{Frame: h.page.Frame, Charts: nil, Events: nil},
	}).Register(h.page.Router())

	return h
}

// get requests a page.
//
// Parameters:
//   - t: the test.
//   - target: the path.
//
// Returns:
//   - int: the status code.
//   - string: the page.
func (h *fixture) get(t *testing.T, target string) (int, string) {
	t.Helper()

	reply := h.page.Get(t, target)

	return reply.Status, reply.Body
}

// TestOverviewPicks covers which dashboard the Overview draws. It draws the
// one named, or else the user's start dashboard, or else the first. A named
// one the user cannot see is refused.
func TestOverviewPicks(t *testing.T) {
	t.Parallel()

	first := dashboards.Dashboard{ID: "first", Name: "First", Layout: dashboards.Layout{}, Editable: true}
	shared := dashboards.Dashboard{ID: "fleet", Name: "Fleet", Owner: "nick", Shared: true, Layout: dashboards.Layout{}}

	h := newFixture(t, auth.RoleViewer)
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
