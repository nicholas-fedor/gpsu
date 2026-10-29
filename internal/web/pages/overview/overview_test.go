// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/overview/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	fleetUI "github.com/nicholas-fedor/gpsu/internal/web/ui/fleet"
)

// fixture is the Overview behind a harness. Mocks stand in for what it
// consumes.
type fixture struct {
	// page signs requests in and holds the frame.
	page *pagetest.Harness

	// boards is the dashboards.
	boards *mocks.MockDashboards

	// users reads owners' names.
	users *mocks.MockUsers

	// defaults are the override choices.
	defaults *mocks.MockDefaults

	// summaryErr fails the summary when it is set.
	summaryErr error

	// fleet summarizes the servers. It answers with summary and summaryErr.
	fleet *mocks.MockFleet

	// summary is what the fleet answers. It holds one server unless a test
	// sets another.
	summary fleetUI.Summary
}

// newFixture returns the Overview for a caller of a role. It shows one server.
// Handing all to the iDRAC lasts an hour.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T, role auth.Role) *fixture {
	t.Helper()

	h := &fixture{
		page: pagetest.New(t, role), boards: mocks.NewMockDashboards(t), users: mocks.NewMockUsers(t),
		defaults: mocks.NewMockDefaults(t), fleet: mocks.NewMockFleet(t), summaryErr: nil,
		summary: fleetUI.Summary{Kinds: nil, Attention: nil, Total: 1, Attending: 0, More: 0},
	}

	h.fleet.EXPECT().Summary(mock.Anything).RunAndReturn(func(context.Context) (fleetUI.Summary, error) {
		return h.summary, h.summaryErr
	}).Maybe()

	New(Deps{
		Frame: h.page.Frame, Users: h.users, Dashboards: h.boards, Defaults: h.defaults,
		Widgets: widgets.Deps{Frame: h.page.Frame, Charts: nil, Events: nil}, Servers: func() []string { return []string{pagetest.Server} },
		Fleet: h.fleet,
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

// TestFleet covers who controls each server's fans on the Overview. Every role
// sees each server's badge. The live stream updates it. A role that may hand
// off is offered handing all to the iDRAC for as long as the defaults say.
// Defaults that cannot be read fail the page.
func TestFleet(t *testing.T) {
	t.Parallel()

	empty := dashboards.Dashboard{ID: "first", Name: "First", Layout: dashboards.Layout{}}

	for role, offered := range map[auth.Role]bool{auth.RoleViewer: false, auth.RoleOperator: true} {
		h := newFixture(t, role)
		h.boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{empty}, nil)
		h.boards.EXPECT().Get(mock.Anything, mock.Anything, "").Return(empty, nil)
		h.defaults.EXPECT().Overrides(mock.Anything).Return(defaults.Builtin().Overrides, nil).Maybe()

		code, body := h.get(t, "/")
		require.Equal(t, http.StatusOK, code)
		assert.Contains(t, body, `<span data-control-badge="r730xd">`, "%+v", role)
		assert.Contains(t, body, "Curve · 12%", "%+v", role)
		assert.Equal(t, offered, strings.Contains(body, "for 1 hour?"), "%+v", role)
	}

	h := newFixture(t, auth.RoleOperator)
	h.boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{empty}, nil)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "").Return(empty, nil)
	h.defaults.EXPECT().Overrides(mock.Anything).Return(defaults.Overrides{}, errors.New("gone"))

	code, _ := h.get(t, "/")
	assert.Equal(t, http.StatusInternalServerError, code)
}

// TestFleetSummary covers the Overview of more than six servers. It shows the
// summary in place of each server's badge. Its live stream keeps the
// summary current.
func TestFleetSummary(t *testing.T) {
	t.Parallel()

	empty := dashboards.Dashboard{ID: "first", Name: "First", Layout: dashboards.Layout{}}
	h := newFixture(t, auth.RoleViewer)
	h.boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{empty}, nil)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "").Return(empty, nil)
	h.summary = fleetUI.Summary{
		Kinds: []ui.Filter{{Key: "curve", Label: "Curve", Count: 6}}, Attention: []ui.ControlView{
			{Server: "r640-nas", Label: "Stopped", Detail: "", Tone: ui.ToneCritical},
		}, Total: 7, Attending: 1, More: 0,
	}

	code, body := h.get(t, "/")
	require.Equal(t, http.StatusOK, code)

	for _, part := range []string{"7 servers", `href="/servers?filter=curve"`, "Needs attention", ">Stopped<", "summary=on"} {
		assert.Contains(t, body, part)
	}

	assert.NotContains(t, body, `<span data-control-badge="r730xd">`, "a summary shows no badge per server")
}

// TestFleetSummaryFails covers a summary that can't be read. The page fails.
func TestFleetSummaryFails(t *testing.T) {
	t.Parallel()

	empty := dashboards.Dashboard{ID: "first", Name: "First", Layout: dashboards.Layout{}}
	h := newFixture(t, auth.RoleViewer)
	h.boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{empty}, nil)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "").Return(empty, nil)
	h.summaryErr = errors.New("database gone")

	code, _ := h.get(t, "/")
	assert.Equal(t, http.StatusInternalServerError, code)
}

// TestOverviewPicks covers which dashboard the Overview draws. It draws the
// one named. Without a name it draws the user's start dashboard. Without one
// of those it draws the site's. Without that it draws the built-in one of
// the last 24 hours. A user who cannot see that one gets their first. A
// named one the user cannot see is refused.
func TestOverviewPicks(t *testing.T) {
	t.Parallel()

	first := dashboards.Dashboard{ID: "first", Name: "First", Layout: dashboards.Layout{}, Editable: true}
	shared := dashboards.Dashboard{ID: "fleet", Name: "Fleet", Owner: "nick", Shared: true, Layout: dashboards.Layout{}}

	day := dashboards.Dashboard{ID: dashboards.DefaultID, Name: "Last 24 hours", Layout: dashboards.Layout{}}

	h := newFixture(t, auth.RoleViewer)
	h.boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{first, shared, day}, nil).Once()
	h.boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{first, shared}, nil).Once()
	h.boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{first, shared, day}, nil)
	h.boards.EXPECT().Site(mock.Anything).Return(dashboards.Site{Hidden: nil, Start: "gone"}, nil).Twice()
	h.boards.EXPECT().Site(mock.Anything).Return(dashboards.Site{Hidden: nil, Start: "fleet"}, nil).Once()
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "").Return(dashboards.Dashboard{}, dashboards.ErrNotFound)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "fleet").Return(shared, nil)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "gone").Return(dashboards.Dashboard{}, dashboards.ErrNotFound)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "broken").Return(dashboards.Dashboard{}, errors.New("gone"))
	h.users.EXPECT().Get(mock.Anything, "nick").Return(users.User{Name: "Nick Fedor"}, nil)

	code, body := h.get(t, "/")
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `href="/dashboards/default" class="rounded-md px-3 py-1.5 font-medium bg-surface`)

	code, body = h.get(t, "/")
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `href="/dashboards/first" class="rounded-md px-3 py-1.5 font-medium bg-surface`)

	code, body = h.get(t, "/")
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `href="/dashboards/fleet" class="rounded-md px-3 py-1.5 font-medium bg-surface`)

	code, body = h.get(t, "/dashboards/fleet")
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Shared by Nick Fedor")

	code, _ = h.get(t, "/dashboards/gone")
	assert.Equal(t, http.StatusNotFound, code)

	code, _ = h.get(t, "/dashboards/broken")
	assert.Equal(t, http.StatusInternalServerError, code)
}

// TestOverviewActions covers the actions above a dashboard. A role that may
// build dashboards may duplicate the drawn one. An admin drawing a built-in
// one may manage the built-in ones. Built-in tabs are not marked shared.
func TestOverviewActions(t *testing.T) {
	t.Parallel()

	day := dashboards.Dashboard{ID: dashboards.DefaultID, Name: "Last 24 hours", Shared: true, Layout: dashboards.Layout{}}
	mine := dashboards.Dashboard{ID: "mine", Name: "Mine", Owner: "operator", Editable: true, Layout: dashboards.Layout{}}

	for role, managed := range map[auth.Role]bool{auth.RoleOperator: false, auth.RoleAdmin: true} {
		h := newFixture(t, role)
		h.boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{mine, day}, nil)
		h.boards.EXPECT().Get(mock.Anything, mock.Anything, mock.Anything).Return(day, nil)
		h.defaults.EXPECT().Overrides(mock.Anything).Return(defaults.Builtin().Overrides, nil)

		code, body := h.get(t, "/dashboards/default")
		require.Equal(t, http.StatusOK, code)
		assert.Contains(t, body, `href="/dashboards/new/edit?from=default"`, "%+v", role)
		assert.Equal(t, managed, strings.Contains(body, `href="/settings/dashboards"`), "%+v", role)
		assert.NotContains(t, body, ">Shared</span>", "%+v", role)
	}

	viewer := newFixture(t, auth.RoleViewer)
	viewer.boards.EXPECT().List(mock.Anything, mock.Anything).Return([]dashboards.Dashboard{day}, nil)
	viewer.boards.EXPECT().Get(mock.Anything, mock.Anything, mock.Anything).Return(day, nil)

	_, body := viewer.get(t, "/dashboards/default")
	assert.NotContains(t, body, "Duplicate", "a viewer may not build dashboards")
}
