// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
)

// draft is a dashboard body.
const draft = `{"name":"Mine","shared":false,"layout":{"widgets":[]}}`

// TestDashboardRoutes covers the dashboards: each route passing the caller
// and draft through, each failure mapped to its status, and bad bodies
// refused before they reach the dashboards.
func TestDashboardRoutes(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleOperator)
	caller := dashboards.Caller{Access: h.caller.Access, Subject: "operator"}
	saved := dashboards.Dashboard{ID: "d1", Name: "Mine", Owner: "operator", Editable: true}
	want := dashboards.Draft{Name: "Mine", Layout: dashboards.Layout{Widgets: []dashboards.Widget{}}, Shared: false}

	h.boards.EXPECT().List(mock.Anything, caller).Return([]dashboards.Dashboard{saved}, nil).Once()
	h.boards.EXPECT().Create(mock.Anything, caller, want).Return(saved, nil).Once()
	h.boards.EXPECT().Get(mock.Anything, caller, "d1").Return(saved, nil).Once()
	h.boards.EXPECT().Update(mock.Anything, caller, "d1", want).Return(saved, nil).Once()
	h.boards.EXPECT().Delete(mock.Anything, caller, "d1").Return(nil).Once()

	for _, test := range []struct {
		method, target, body string
		want                 int
	}{
		{http.MethodGet, "/api/v1/dashboards", "", http.StatusOK},
		{http.MethodPost, "/api/v1/dashboards", draft, http.StatusCreated},
		{http.MethodGet, "/api/v1/dashboards/d1", "", http.StatusOK},
		{http.MethodPut, "/api/v1/dashboards/d1", draft, http.StatusOK},
		{http.MethodDelete, "/api/v1/dashboards/d1", "", http.StatusNoContent},
		{http.MethodPost, "/api/v1/dashboards", `[]`, http.StatusBadRequest},
		{http.MethodPut, "/api/v1/dashboards/d1", `[]`, http.StatusBadRequest},
	} {
		code, _ := h.do(t, test.method, test.target, test.body)
		assert.Equal(t, test.want, code, "%s %s", test.method, test.target)
	}

	failing := newHarness(t, auth.RoleOperator)
	failing.boards.EXPECT().List(mock.Anything, mock.Anything).Return(nil, errBroken).Once()

	code, _ := failing.do(t, http.MethodGet, "/api/v1/dashboards", "")
	assert.Equal(t, http.StatusInternalServerError, code)

	for err, want := range map[error]int{
		fmt.Errorf("%w: no", dashboards.ErrInvalid): http.StatusBadRequest,
		dashboards.ErrForbidden:                     http.StatusForbidden,
		dashboards.ErrNotFound:                      http.StatusNotFound,
		dashboards.ErrTooMany:                       http.StatusConflict,
		errBroken:                                   http.StatusInternalServerError,
	} {
		failing.boards.EXPECT().Delete(mock.Anything, mock.Anything, "x").Return(err).Once()

		code, _ = failing.do(t, http.MethodDelete, "/api/v1/dashboards/x", "")
		assert.Equal(t, want, code, "%+v", err)
	}
}
