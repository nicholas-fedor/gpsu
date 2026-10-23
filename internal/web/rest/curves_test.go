// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// quiet is a curve the tests save.
var quiet = curve.Curve{{Temp: 45, Percent: 10}, {Temp: 72, Percent: 50}}

// TestCurveOf covers a server's curve and its history. A server that was
// never changed has no update time. An unknown server is not found. A failed
// query is an error.
func TestCurveOf(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	created := time.Date(2026, time.October, 22, 9, 0, 0, 0, time.UTC)

	h.curves.EXPECT().Get(mock.Anything, "r730xd").Return(revisions.View{
		State:  store.CurveState{Updated: created, Server: "r730xd", UpdatedBy: "nick", RevisionID: 2, Pinned: true},
		Active: quiet, Configured: quiet[:1],
		Revisions: []store.Revision{{Created: created, Server: "r730xd", Author: "nick", Reason: "why", Curve: quiet, ID: 2}},
	}, nil).Once()
	h.curves.EXPECT().Get(mock.Anything, "r720").Return(revisions.View{}, revisions.ErrUnknownServer).Once()
	h.curves.EXPECT().Get(mock.Anything, "broken").Return(revisions.View{}, errBroken).Once()
	h.curves.EXPECT().Get(mock.Anything, "new").Return(revisions.View{
		State: store.CurveState{Server: "new"}, Active: quiet, Configured: quiet,
	}, nil).Once()

	code, body := h.do(t, http.MethodGet, "/api/v1/servers/r730xd/curve", "")
	require.Equal(t, http.StatusOK, code, body)
	assert.JSONEq(t, `{
		"state": {"updated": "2026-10-22T09:00:00Z", "updatedBy": "nick", "revisionId": 2, "pinned": true,
			"learning": false},
		"active": [{"temp": 45, "percent": 10}, {"temp": 72, "percent": 50}],
		"configured": [{"temp": 45, "percent": 10}],
		"revisions": [{"created": "2026-10-22T09:00:00Z", "author": "nick", "reason": "why",
			"curve": [{"temp": 45, "percent": 10}, {"temp": 72, "percent": 50}], "id": 2}]
	}`, body)

	code, _ = h.do(t, http.MethodGet, "/api/v1/servers/r720/curve", "")
	assert.Equal(t, http.StatusNotFound, code)

	code, _ = h.do(t, http.MethodGet, "/api/v1/servers/broken/curve", "")
	assert.Equal(t, http.StatusInternalServerError, code)

	code, body = h.do(t, http.MethodGet, "/api/v1/servers/new/curve", "")
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"updated":null`)
}

// TestSaveCurve covers saving a revision. The curve and the reason reach
// the curves with the caller. A curve the server cannot run says why. A body
// that cannot be read never reaches the curves.
func TestSaveCurve(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleAdmin)
	actor := revisions.Actor{Subject: "admin", Role: auth.RoleAdmin}
	body := `{"curve":[{"temp":45,"percent":10},{"temp":72,"percent":50}],"reason":"quieter"}`

	h.curves.EXPECT().Save(mock.Anything, actor, "r730xd", quiet, "quieter").
		Return(store.Revision{Server: "r730xd", Author: "admin", Reason: "quieter", Curve: quiet, ID: 3}, nil).Once()

	for _, err := range []error{
		fmt.Errorf("%w: %w", revisions.ErrInvalid, control.ErrCurve), revisions.ErrForbidden, revisions.ErrUnknownServer,
		errBroken,
	} {
		h.curves.EXPECT().Save(mock.Anything, actor, "r730xd", mock.Anything, mock.Anything).
			Return(store.Revision{}, err).Once()
	}

	code, reply := h.do(t, http.MethodPut, "/api/v1/servers/r730xd/curve", body)
	require.Equal(t, http.StatusCreated, code, reply)
	assert.Contains(t, reply, `"id":3`)

	code, reply = h.do(t, http.MethodPut, "/api/v1/servers/r730xd/curve", body)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, reply, "invalid curve")

	for _, want := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError} {
		code, _ = h.do(t, http.MethodPut, "/api/v1/servers/r730xd/curve", body)
		assert.Equal(t, want, code)
	}

	for _, bad := range []string{`{"curve":[]}`, `{"curve":"loud"}`, `[]`} {
		code, _ = h.do(t, http.MethodPut, "/api/v1/servers/r730xd/curve", bad)
		assert.Equal(t, http.StatusBadRequest, code, bad)
	}
}

// TestRollbackAndPin covers rolling back and pinning. It also covers turning
// learning on and off. Each reaches the curves with the caller and answers
// without a body. A revision that does not exist is not found. A bad revision never reaches the curves.
func TestRollbackAndPin(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleAdmin)
	actor := revisions.Actor{Subject: "admin", Role: auth.RoleAdmin}

	h.curves.EXPECT().Rollback(mock.Anything, actor, "r730xd", int64(2)).Return(nil).Once()
	h.curves.EXPECT().Rollback(mock.Anything, actor, "r730xd", int64(9)).Return(revisions.ErrNotFound).Once()
	h.curves.EXPECT().Pin(mock.Anything, actor, "r730xd").Return(nil).Once()
	h.curves.EXPECT().Pin(mock.Anything, actor, "r730xd").Return(revisions.ErrForbidden).Once()
	h.curves.EXPECT().Unpin(mock.Anything, actor, "r730xd").Return(nil).Once()
	h.curves.EXPECT().Unpin(mock.Anything, actor, "r730xd").Return(errBroken).Once()
	h.curves.EXPECT().Learn(mock.Anything, actor, "r730xd").Return(nil).Once()
	h.curves.EXPECT().Learn(mock.Anything, actor, "r730xd").Return(revisions.ErrForbidden).Once()
	h.curves.EXPECT().Unlearn(mock.Anything, actor, "r730xd").Return(nil).Once()
	h.curves.EXPECT().Unlearn(mock.Anything, actor, "r730xd").Return(revisions.ErrUnknownServer).Once()

	for _, step := range []struct {
		method, target, body string
		want                 int
	}{
		{http.MethodPost, "/api/v1/servers/r730xd/curve/rollback", `{"revision":2}`, http.StatusNoContent},
		{http.MethodPost, "/api/v1/servers/r730xd/curve/rollback", `{"revision":9}`, http.StatusNotFound},
		{http.MethodPost, "/api/v1/servers/r730xd/curve/rollback", `{"revision":-1}`, http.StatusBadRequest},
		{http.MethodPut, "/api/v1/servers/r730xd/curve/pin", "", http.StatusNoContent},
		{http.MethodPut, "/api/v1/servers/r730xd/curve/pin", "", http.StatusForbidden},
		{http.MethodDelete, "/api/v1/servers/r730xd/curve/pin", "", http.StatusNoContent},
		{http.MethodDelete, "/api/v1/servers/r730xd/curve/pin", "", http.StatusInternalServerError},
		{http.MethodPut, "/api/v1/servers/r730xd/curve/learning", "", http.StatusNoContent},
		{http.MethodPut, "/api/v1/servers/r730xd/curve/learning", "", http.StatusForbidden},
		{http.MethodDelete, "/api/v1/servers/r730xd/curve/learning", "", http.StatusNoContent},
		{http.MethodDelete, "/api/v1/servers/r730xd/curve/learning", "", http.StatusNotFound},
	} {
		code, _ := h.do(t, step.method, step.target, step.body)
		assert.Equal(t, step.want, code, "%s %s %s", step.method, step.target, step.body)
	}
}
