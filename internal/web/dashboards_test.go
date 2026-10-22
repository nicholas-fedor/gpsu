// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/web/rest/mocks"
)

// chartDraft is a dashboard of one chart of r730xd's hottest processor.
const chartDraft = `{"name":"Mine","shared":false,"layout":{"widgets":[{"id":"a","type":"chart","server":"r730xd",
	"width":12,"height":"m","range":"24h","series":[{"metric":"cpu_max_temperature","key":""}],
	"options":{"handoffLines":true,"shadeIdrac":true,"band":false}}]}}`

// TestDashboards covers the dashboards API: the built-in dashboard before
// any, an operator building, renaming, and deleting their own, and viewers
// refused.
func TestDashboards(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	operator := tokenFor(t, fix, "operator", "o", "operators")
	viewer := tokenFor(t, fix, "viewer", "v", "viewers")

	response, body := fix.do(t, http.MethodGet, "/api/v1/dashboards", operator)
	require.Equal(t, http.StatusOK, response.StatusCode, body)

	var list []dashboards.Dashboard

	decode(t, body, &list)
	require.Len(t, list, 1)
	assert.Equal(t, dashboards.DefaultID, list[0].ID)

	code, body := send(t, fix, http.MethodPost, "/api/v1/dashboards", chartDraft, operator)
	require.Equal(t, http.StatusCreated, code, body)

	var created dashboards.Dashboard

	decode(t, body, &created)
	assert.True(t, created.Editable)
	require.Len(t, created.Layout.Widgets, 1)

	code, body = send(t, fix, http.MethodPut, "/api/v1/dashboards/"+created.ID,
		`{"name":"Renamed","shared":false,"layout":{"widgets":[]}}`, operator)
	require.Equal(t, http.StatusOK, code, body)

	response, body = fix.do(t, http.MethodGet, "/api/v1/dashboards/"+created.ID, operator)
	require.Equal(t, http.StatusOK, response.StatusCode)
	decode(t, body, &created)
	assert.Equal(t, "Renamed", created.Name)

	for target, want := range map[string]int{
		"/api/v1/dashboards/" + created.ID: http.StatusNotFound,
		"/api/v1/dashboards/nothing":       http.StatusNotFound,
	} {
		response, _ = fix.do(t, http.MethodGet, target, viewer)
		assert.Equal(t, want, response.StatusCode, target)
	}

	code, _ = send(t, fix, http.MethodPost, "/api/v1/dashboards", chartDraft, viewer)
	assert.Equal(t, http.StatusForbidden, code)

	code, _ = send(t, fix, http.MethodPost, "/api/v1/dashboards", `{"name":"x","layout":[]}`, operator)
	assert.Equal(t, http.StatusBadRequest, code)

	code, _ = send(t, fix, http.MethodPut, "/api/v1/dashboards/"+created.ID, `[]`, operator)
	assert.Equal(t, http.StatusBadRequest, code)

	code, _ = send(t, fix, http.MethodPost, "/api/v1/dashboards",
		`{"name":"","shared":false,"layout":{"widgets":[]}}`, operator)
	assert.Equal(t, http.StatusBadRequest, code)

	code, _ = send(t, fix, http.MethodDelete, "/api/v1/dashboards/"+created.ID, "", operator)
	assert.Equal(t, http.StatusNoContent, code)

	code, _ = send(t, fix, http.MethodDelete, "/api/v1/dashboards/"+created.ID, "", operator)
	assert.Equal(t, http.StatusNotFound, code)
}

// TestDashboardLimits covers the dashboard limit: a user past it is told so
// with a conflict.
func TestDashboardLimits(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	admin := tokenFor(t, fix, "admin", "a", "admins")
	operator := tokenFor(t, fix, "operator", "o", "operators")

	fix.do(t, http.MethodGet, "/api/v1/me", admin)

	code, body := send(t, fix, http.MethodPut, "/api/v1/access",
		`{"limits":{"dashboardsPerUser":1,"widgetsPerDashboard":4,"seriesPerChart":4}}`, admin)
	require.Equal(t, http.StatusOK, code, body)

	code, body = send(t, fix, http.MethodPost, "/api/v1/dashboards", chartDraft, operator)
	require.Equal(t, http.StatusCreated, code, body)

	code, _ = send(t, fix, http.MethodPost, "/api/v1/dashboards", chartDraft, operator)
	assert.Equal(t, http.StatusConflict, code)
}

// TestDashboardFailures covers the dashboards API when the database fails.
func TestDashboardFailures(t *testing.T) {
	t.Parallel()

	failing := mocks.NewMockDashboards(t)
	fix := newFixture(t, func(deps *Deps) { deps.Dashboards = failing })
	viewer := fix.bearer(t, "viewers")

	broken := errors.New("database gone")
	failing.EXPECT().List(mock.Anything, mock.Anything).Return(nil, broken)
	failing.EXPECT().Get(mock.Anything, mock.Anything, "x").Return(dashboards.Dashboard{}, broken)

	response, _ := fix.do(t, http.MethodGet, "/api/v1/dashboards", viewer)
	assert.Equal(t, http.StatusInternalServerError, response.StatusCode)

	response, _ = fix.do(t, http.MethodGet, "/api/v1/dashboards/x", viewer)
	assert.Equal(t, http.StatusInternalServerError, response.StatusCode)
}
