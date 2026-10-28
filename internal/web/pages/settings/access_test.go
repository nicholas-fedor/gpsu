// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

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
)

// table returns the defaults as the access service reports them.
//
// Returns:
//   - access.Table: the table.
func table() access.Table {
	return access.Table{
		Policies: []access.Policy{
			access.DefaultPolicy(auth.RoleViewer), access.DefaultPolicy(auth.RoleOperator),
			access.DefaultPolicy(auth.RoleAdmin),
		},
		Limits: access.DefaultLimits(), Changed: false,
	}
}

// form returns an Access form that turns sharing on for operators and sets
// each limit.
//
// Returns:
//   - url.Values: the form.
func form() url.Values {
	return url.Values{
		"viewer.seeSharedDashboards": {"on"}, "viewer.range": {"24h"}, "operator.shareDashboards": {"on"},
		"operator.range": {"7d"}, "operator.tokens": {"role"}, fieldDashboards: {"5"}, fieldWidgets: {"12"},
		fieldSeries: {" 8 "},
	}
}

// TestShowAccess covers the Access page drawn from the defaults. Switches
// show each role's grants. What a role decides shows as fixed text. The
// limits show their values. A change just made is confirmed.
func TestShowAccess(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.access.EXPECT().Table(mock.Anything).Return(table(), nil)

	reply := h.page.Get(t, "/settings/access?done=saved")
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"<title>Settings · gpsu</title>", `name="viewer.seeSharedDashboards" value="on" checked`,
		`name="operator.buildDashboards" value="on" checked`, "Set and end overrides", "· set by role",
		`<option value="24h" selected>24 hours</option>`, `<option value="read" selected>Read only</option>`,
		`name="dashboards" value="5"`, "Access settings saved.", `popovertarget="tip-seeConnection"`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.NotContains(t, reply.Body, `name="viewer.buildDashboards" value="on" checked`)
	assert.NotContains(t, reply.Body, `name="operator.handToIdrac"`, "an operator's hand-off comes with the role")
}

// TestSaveAccess covers saving the Access form. Every switch the form shows is
// read as on or off. The limits are read as whole numbers. A form the service
// refuses is explained. Any other failure is an error.
func TestSaveAccess(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.access.EXPECT().Table(mock.Anything).Return(table(), nil).Maybe()
	h.access.EXPECT().Save(mock.Anything, "admin", mock.MatchedBy(func(settings access.Settings) bool {
		viewer, operator := settings.Roles[auth.RoleViewer], settings.Roles[auth.RoleOperator]

		return viewer.Grants[access.SeeSharedDashboards] && !viewer.Grants[access.BuildDashboards] &&
			len(viewer.Grants) == len(access.Capabilities()) && operator.Grants[access.ShareDashboards] &&
			len(operator.Grants) == len(access.Capabilities())-1 && operator.TokenAccess == access.TokenRole &&
			viewer.TokenAccess == "" && operator.LongestRange == access.RangeWeek &&
			*settings.Limits == access.Limits{DashboardsPerUser: 5, WidgetsPerDashboard: 12, SeriesPerChart: 8}
	})).Return(nil).Once()
	h.access.EXPECT().Save(mock.Anything, "admin", mock.Anything).
		Return(refusal.Newf(access.ErrInvalid, "unknown range %q", "2w")).Once()
	h.access.EXPECT().Save(mock.Anything, "admin", mock.Anything).Return(errors.New("gone")).Once()

	reply := h.page.Post(t, "/settings/access", form())
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/access?done=saved", reply.Header.Get("Location"))

	reply = h.page.Post(t, "/settings/access", form())
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. Unknown range &#34;2w&#34;.")

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/access", form()).Status)

	broken := form()
	broken.Set(fieldWidgets, "many")

	reply = h.page.Post(t, "/settings/access", broken)
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "A limit is not a whole number.")
}

// TestResetAccess covers resetting every role to its defaults. It also covers a
// reset or a read that fails.
func TestResetAccess(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.access.EXPECT().Reset(mock.Anything, "admin").Return(nil).Once()
	h.access.EXPECT().Reset(mock.Anything, "admin").Return(errors.New("gone")).Once()
	h.access.EXPECT().Table(mock.Anything).Return(access.Table{}, errors.New("gone")).Once()

	reply := h.page.Post(t, "/settings/access/reset", url.Values{})
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/access?done=reset", reply.Header.Get("Location"))

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/access/reset", url.Values{}).Status)
	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/settings/access").Status)
}
