// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/server/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
)

// post submits a form.
//
// Parameters:
//   - t: the test.
//   - h: the fixture.
//   - target: the path.
//   - form: the form's fields.
//
// Returns:
//   - int: the status code.
//   - http.Header: the response's headers.
//   - string: the body.
func post(t *testing.T, h *fixture, target string, form url.Values) (int, http.Header, string) {
	t.Helper()

	reply := h.page.Post(t, target, form)

	return reply.Status, reply.Header, reply.Body
}

// quiet stubs the history chart of a server page. These tests do not look at
// it.
//
// Parameters:
//   - h: the fixture.
func quiet(h *fixture) {
	h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return([]charts.SeriesInfo{}, nil).Maybe()
}

// TestOverrideControls covers the override controls each role sees. Operators
// see the form and the handoff. Viewers see neither.
func TestOverrideControls(t *testing.T) {
	t.Parallel()

	operator := newFixture(t, auth.RoleOperator)
	quiet(operator)

	code, body := operator.get(t, "/servers/r730xd")
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Review override")
	assert.Contains(t, body, "Hand off to iDRAC")
	assert.Contains(t, body, `<option value="2h0m0s" selected>2 hours</option>`)

	viewer := newFixture(t, auth.RoleViewer)
	quiet(viewer)

	code, body = viewer.get(t, "/servers/r730xd")
	require.Equal(t, http.StatusOK, code)
	assert.NotContains(t, body, "Review override")
	assert.NotContains(t, body, "/override?kind=auto", "a viewer may not hand off to the iDRAC")
}

// TestReviewOverride covers the review of an override. The review asks a
// question that says what the override does. It holds the override to confirm.
// A form that cannot be read is explained. So is a duration past the longest
// allowed.
func TestReviewOverride(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleOperator)
	quiet(h)

	code, body := h.get(t, "/servers/r730xd/override?kind=fixed&percent=40&duration=2h0m0s")
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Run r730xd&#39;s fans at 40% for 2 hours?")
	assert.Contains(t, body, `name="percent" value="40"`)
	assert.Contains(t, body, `role="alertdialog"`)

	code, body = h.get(t, "/servers/r730xd/override?kind=auto&duration=1h0m0s")
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Hand off r730xd&#39;s fans to the iDRAC for 1 hour?")

	for _, query := range []string{"kind=fixed&percent=x&duration=1h0m0s", "kind=fixed&percent=40&duration=25h0m0s"} {
		code, body = h.get(t, "/servers/r730xd/override?"+query)
		require.Equal(t, http.StatusOK, code)
		assert.Contains(t, body, `role="alert"`, query)
		assert.NotContains(t, body, `role="alertdialog"`, query)
	}
}

// TestOverrideChoicesFail covers override choices that cannot be read. The
// server's page and the review fail.
func TestOverrideChoicesFail(t *testing.T) {
	t.Parallel()

	overrides := mocks.NewMockOverrides(t)
	overrides.EXPECT().Get(pagetest.Server).Return(nil).Maybe()

	page := pagetest.NewWith(t, auth.RoleOperator, overrides)
	choices := mocks.NewMockDefaults(t)
	choices.EXPECT().Overrides(mock.Anything).Return(defaults.Overrides{}, errors.New("database gone"))

	New(Deps{
		Frame: page.Frame, Overrides: overrides, Defaults: choices, Curves: nil, Live: page.Hub, Configs: page.Configs,
		Widgets: widgets.Deps{Frame: page.Frame, Charts: nil, Configs: page.Configs, Events: nil},
	}).Register(page.Router())

	for _, target := range []string{"/servers/r730xd", "/servers/r730xd/override?kind=auto&duration=1h0m0s"} {
		assert.Equal(t, http.StatusInternalServerError, page.Get(t, target).Status, target)
	}
}

// TestSetOverridePage covers confirming an override. The override is set as
// reviewed by the signed-in user. The page goes back to the server. Each
// failure is answered.
func TestSetOverridePage(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleOperator)
	quiet(h)

	actor := overrides.Actor{Access: h.page.Caller.Access, Subject: "operator", Role: auth.RoleOperator}
	h.overrides.EXPECT().Set(mock.Anything, actor, "r730xd", overrides.Request{
		Kind: control.OverrideFixed, Duration: 2 * time.Hour, Percent: 40,
	}).Return(control.Override{}, nil).Once()

	for _, err := range []error{
		refusal.Newf(overrides.ErrInvalid, "too slow"), overrides.ErrForbidden, errors.New("database gone"),
	} {
		h.overrides.EXPECT().Set(mock.Anything, actor, "r730xd", mock.Anything).Return(control.Override{}, err).Once()
	}

	form := url.Values{"kind": {"fixed"}, "percent": {"40"}, "duration": {"2h0m0s"}}

	code, header, _ := post(t, h, "/servers/r730xd/override", form)
	require.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/servers/r730xd", header.Get("Location"))

	code, _, body := post(t, h, "/servers/r730xd/override", form)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "The override was not set. Too slow.")

	for _, want := range []int{http.StatusForbidden, http.StatusInternalServerError} {
		code, _, _ = post(t, h, "/servers/r730xd/override", form)
		assert.Equal(t, want, code)
	}

	code, _, _ = post(t, h, "/servers/r730xd/override", url.Values{"kind": {"loud"}, "duration": {"1h"}})
	assert.Equal(t, http.StatusBadRequest, code)

	code, _, _ = post(t, h, "/servers/r720/override", form)
	assert.Equal(t, http.StatusNotFound, code)
}

// TestActiveOverride covers an active override. The page says what the
// override does and until when. It names who set it for a role that may see
// that. The override can be ended early.
func TestActiveOverride(t *testing.T) {
	t.Parallel()

	override := &control.Override{
		Expires: time.Date(2026, time.October, 21, 14, 30, 0, 0, time.Local), Actor: "nick", Kind: control.OverrideFixed,
		Percent: 40,
	}

	for role, by := range map[auth.Role]bool{auth.RoleOperator: true, auth.RoleViewer: false} {
		h := newFixture(t, role)
		quiet(h)
		h.overrides.ExpectedCalls = nil
		h.overrides.EXPECT().Get("r730xd").Return(override)

		code, body := h.get(t, "/servers/r730xd")
		require.Equal(t, http.StatusOK, code)
		assert.Contains(t, body, `<h2 id="active-title" class="panel-title">Override · 40%</h2>`)
		assert.Contains(t, body, "Ends at 14:30.")
		assert.Equal(t, by, strings.Contains(body, "set by nick"), "%+v", role)
		assert.Equal(t, by, strings.Contains(body, "End override"), "%+v", role)
	}

	override.Kind = control.OverrideAuto
	h := newFixture(t, auth.RoleOperator)
	quiet(h)
	h.overrides.ExpectedCalls = nil
	h.overrides.EXPECT().Get("r730xd").Return(override)

	_, body := h.get(t, "/servers/r730xd")
	assert.Contains(t, body, `<h2 id="active-title" class="panel-title">Override · iDRAC auto</h2>`)

	h = newFixture(t, auth.RoleOperator)
	h.overrides.EXPECT().Clear(mock.Anything, mock.Anything, "r730xd").Return(nil).Once()
	h.overrides.EXPECT().Clear(mock.Anything, mock.Anything, "r730xd").Return(overrides.ErrForbidden).Once()
	h.overrides.EXPECT().Clear(mock.Anything, mock.Anything, "r730xd").Return(errors.New("database gone")).Once()

	for _, want := range []int{http.StatusSeeOther, http.StatusForbidden, http.StatusInternalServerError} {
		code, _, _ := post(t, h, "/servers/r730xd/override/end", url.Values{})
		assert.Equal(t, want, code)
	}

	code, _, _ := post(t, h, "/servers/r720/override/end", url.Values{})
	assert.Equal(t, http.StatusNotFound, code)
}

// TestHandAllPage covers handing every server to the iDRAC from a form. The
// request reaches the overrides with the caller and every server. The page goes
// back to where the form was. A role that may not is refused. Any other failure
// is an error.
func TestHandAllPage(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleOperator)
	actor := overrides.Actor{Access: h.page.Caller.Access, Subject: "operator", Role: auth.RoleOperator}

	h.overrides.EXPECT().HandAll(mock.Anything, actor, []string{pagetest.Server}).Return(nil).Twice()
	h.overrides.EXPECT().HandAll(mock.Anything, actor, mock.Anything).Return(overrides.ErrForbidden).Once()
	h.overrides.EXPECT().HandAll(mock.Anything, actor, mock.Anything).Return(errors.New("database gone")).Once()

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/servers/hand-all", http.NoBody)
	request.Header.Set("Referer", "/dashboards/fleet")

	reply := h.page.Send(t, request)
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/dashboards/fleet", reply.Header.Get("Location"))

	code, header, _ := post(t, h, "/servers/hand-all", url.Values{})
	assert.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/", header.Get("Location"), "without a referrer the Overview is next")

	for _, want := range []int{http.StatusForbidden, http.StatusInternalServerError} {
		code, _, _ = post(t, h, "/servers/hand-all", url.Values{})
		assert.Equal(t, want, code)
	}
}

// TestOverrideHelpers covers reading an override form.
func TestOverrideHelpers(t *testing.T) {
	t.Parallel()

	request, err := requestOf("auto", "ignored", "30m")
	require.NoError(t, err)
	assert.Equal(t, overrides.Request{Kind: control.OverrideAuto, Duration: 30 * time.Minute, Percent: 0}, request)

	for _, form := range [][3]string{{"fixed", "40", "0s"}, {"fixed", "40", "x"}, {"fast", "40", "1h"}, {"fixed", "NaN", "1h"}} {
		_, err = requestOf(form[0], form[1], form[2])
		require.ErrorIs(t, err, errBadOverride, "%+v", form)
	}
}
