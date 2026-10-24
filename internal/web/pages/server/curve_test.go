// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
)

// revisionView returns r730xd running revision 3. That revision is a quieter
// curve.
//
// Returns:
//   - revisions.View: the view.
func revisionView() revisions.View {
	created := time.Date(2026, time.October, 22, 9, 0, 0, 0, time.UTC)
	quiet := curve.Curve{{Temp: 45, Percent: 10}, {Temp: 72, Percent: 50}}

	return revisions.View{
		State: store.CurveState{Server: pagetest.Server, RevisionID: 3}, Active: quiet,
		Configured: pagetest.Config().Policy.Curve,
		Revisions: []store.Revision{
			{Created: created, Server: pagetest.Server, Author: "nick", Reason: "quieter", Curve: quiet, ID: 3},
			{Created: created, Server: pagetest.Server, Author: "nick", Reason: "first", Curve: quiet, ID: 2},
		},
	}
}

// TestCurveCardOfRevision covers a server running a revision. The card says
// which and lists the revisions. It draws the configured curve beneath. An
// admin may roll back and pin. A viewer may do neither.
func TestCurveCardOfRevision(t *testing.T) {
	t.Parallel()

	admin := newFixtureWith(t, auth.RoleAdmin, revisionView(), nil)
	quiet(admin)

	code, body := admin.get(t, "/servers/r730xd")
	require.Equal(t, http.StatusOK, code)

	for _, part := range []string{
		"Current curve: revision 3", "quieter", `name="revision" value="2"`, "Use template curve",
		`action="/servers/r730xd/curve/pin"`, `stroke-dasharray="6 4"`,
	} {
		assert.Contains(t, body, part)
	}

	viewer := newFixtureWith(t, auth.RoleViewer, revisionView(), nil)
	quiet(viewer)

	_, body = viewer.get(t, "/servers/r730xd")
	assert.Contains(t, body, "Current curve: revision 3")
	assert.NotContains(t, body, "/curve/rollback")
}

// TestCurveCardFails covers a curve that cannot be read. The page is not
// drawn.
func TestCurveCardFails(t *testing.T) {
	t.Parallel()

	h := newFixtureWith(t, auth.RoleAdmin, revisions.View{}, errors.New("database gone"))
	quiet(h)

	code, _ := h.get(t, "/servers/r730xd")
	assert.Equal(t, http.StatusInternalServerError, code)
}

// TestChangeCurve covers the curve's forms. Each reaches the curves with the
// caller. Each then shows the server again. Each failure is answered. A curve
// the server cannot run is explained on the page.
func TestChangeCurve(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	quiet(h)

	actor := revisions.Actor{Subject: "admin", Role: auth.RoleAdmin}
	h.curves.EXPECT().Rollback(mock.Anything, actor, "r730xd", int64(2)).Return(nil).Once()
	h.curves.EXPECT().Pin(mock.Anything, actor, "r730xd").Return(nil).Once()
	h.curves.EXPECT().Unpin(mock.Anything, actor, "r730xd").Return(nil).Once()
	h.curves.EXPECT().Learn(mock.Anything, actor, "r730xd").Return(nil).Once()
	h.curves.EXPECT().Unlearn(mock.Anything, actor, "r730xd").Return(nil).Once()

	for _, path := range []string{"rollback", "pin", "unpin", "learn", "unlearn"} {
		code, header, _ := post(t, h, "/servers/r730xd/curve/"+path, url.Values{"revision": {"2"}})
		assert.Equal(t, http.StatusSeeOther, code, path)
		assert.Equal(t, "/servers/r730xd", header.Get("Location"), path)
	}

	for _, err := range []error{
		revisions.ErrForbidden, revisions.ErrNotFound, fmt.Errorf("%w: %w", revisions.ErrInvalid, control.ErrCurve),
		errors.New("database gone"),
	} {
		h.curves.EXPECT().Rollback(mock.Anything, actor, "r730xd", int64(2)).Return(err).Once()
	}

	for _, want := range []int{
		http.StatusForbidden, http.StatusNotFound, http.StatusBadRequest, http.StatusInternalServerError,
	} {
		code, _, body := post(t, h, "/servers/r730xd/curve/rollback", url.Values{"revision": {"2"}})
		assert.Equal(t, want, code)

		if want == http.StatusBadRequest {
			assert.Contains(t, body, "Curve not changed")
		}
	}

	code, _, _ := post(t, h, "/servers/r730xd/curve/rollback", url.Values{"revision": {"latest"}})
	assert.Equal(t, http.StatusBadRequest, code)

	code, _, _ = post(t, h, "/servers/r720/curve/pin", url.Values{})
	assert.Equal(t, http.StatusNotFound, code)
}
