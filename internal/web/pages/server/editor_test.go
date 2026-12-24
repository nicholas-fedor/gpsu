// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
	serverUI "github.com/nicholas-fedor/gpsu/internal/web/ui/server"
)

// editorForm is a draft of two points as the editor posts it.
//
// Parameters:
//   - op: the button pressed, or "".
//   - reason: why the curve changes.
//
// Returns:
//   - url.Values: the form.
func editorForm(op, reason string) url.Values {
	return url.Values{"temp": {"45", "72"}, "percent": {"10", "50"}, "reason": {reason}, "op": {op}}
}

// TestShowEditor covers opening the editor. It starts from the curve the
// server runs. Its preview draws that curve beneath the draft and has hover
// areas. Only admins may open it. An unknown server is not found.
func TestShowEditor(t *testing.T) {
	t.Parallel()

	admin := newFixtureWith(t, auth.RoleAdmin, revisionView(), nil)

	code, body := admin.get(t, "/servers/r730xd/curve/edit")
	require.Equal(t, http.StatusOK, code)

	for _, part := range []string{
		"Edit curve", `name="temp" value="45"`, `name="percent" value="50"`, `value="remove:1"`,
		`hx-post="/servers/r730xd/curve/edit"`, `<g id="curve-editor-legend">`, ">Current</text>",
		`href="/servers/r730xd"`,
	} {
		assert.Contains(t, body, part)
	}

	assert.Less(t, strings.Index(body, `value="preview"`), strings.Index(body, `value="remove:0"`),
		"Enter presses the preview button rather than Remove")

	assert.Equal(t, http.StatusNotFound, admin.page.Get(t, "/servers/r720/curve/edit").Status)

	operator := newFixtureWith(t, auth.RoleOperator, revisionView(), nil)
	assert.Equal(t, http.StatusForbidden, operator.page.Get(t, "/servers/r730xd/curve/edit").Status)

	quiet(admin)
	_, body = admin.get(t, "/servers/r730xd")
	assert.Contains(t, body, `href="/servers/r730xd/curve/edit"`, "the curve card links to the editor")
}

// TestEditCurveSteps covers the editor's buttons. Adding puts a warmer point
// after the last. Removing drops the point named. Typing redraws the preview
// alone for htmx. Its problem names the point.
func TestEditCurveSteps(t *testing.T) {
	t.Parallel()

	h := newFixtureWith(t, auth.RoleAdmin, revisionView(), nil)

	code, _, body := post(t, h, "/servers/r730xd/curve/edit", editorForm(opAdd, ""))
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `name="temp" value="77"`)
	assert.Equal(t, 2, strings.Count(body, `name="percent" value="50"`), "a new point is as fast as the last")

	_, _, body = post(t, h, "/servers/r730xd/curve/edit", editorForm("remove:0", ""))
	assert.NotContains(t, body, `name="temp" value="45"`)
	assert.Contains(t, body, "A curve needs at least two points.")

	form := editorForm("", "")
	form["percent"] = []string{"10", "5"}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/servers/r730xd/curve/edit",
		strings.NewReader(form.Encode()))
	request.Header.Set(fiber.HeaderContentType, fiber.MIMEApplicationForm)
	request.Header.Set("Hx-Request", "true")

	reply := h.page.Send(t, request)
	require.Equal(t, http.StatusOK, reply.Status)
	assert.True(t, strings.HasPrefix(reply.Body, `<section id="curve-preview"`), "htmx gets the preview alone")
	assert.Contains(t, reply.Body, "Point 2 lowers the speed from 10 to 5 %.")
}

// TestSaveCurve covers saving a draft. It reaches the curves in Celsius with
// the reason and the caller. A save without a reason asks for one. A draft
// that does not read is not sent. Each refusal is answered.
func TestSaveCurve(t *testing.T) {
	t.Parallel()

	h := newFixtureWith(t, auth.RoleAdmin, revisionView(), nil)
	actor := revisions.Actor{Subject: "admin", Role: auth.RoleAdmin}
	drafted := curve.Curve{{Temp: 45, Percent: 10}, {Temp: 72, Percent: 50}}

	h.curves.EXPECT().Save(mock.Anything, actor, "r730xd", drafted, "quieter").Return(store.Revision{}, nil).Once()

	for _, err := range []error{
		fmt.Errorf("%w: %w", revisions.ErrInvalid, control.ErrCurve), revisions.ErrForbidden,
		revisions.ErrUnknownServer, errors.New("database gone"),
	} {
		h.curves.EXPECT().Save(mock.Anything, actor, "r730xd", drafted, "quieter").
			Return(store.Revision{}, err).Once()
	}

	code, header, _ := post(t, h, "/servers/r730xd/curve/edit", editorForm(opSave, "quieter"))
	assert.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/servers/r730xd", header.Get("Location"))

	for _, want := range []int{
		http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError,
	} {
		got, _, body := post(t, h, "/servers/r730xd/curve/edit", editorForm(opSave, "quieter"))
		assert.Equal(t, want, got)

		if want == http.StatusBadRequest {
			assert.Contains(t, body, "Curve not saved")
		}
	}

	code, _, body := post(t, h, "/servers/r730xd/curve/edit", editorForm(opSave, " "))
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "Enter a reason for this change.")

	form := editorForm(opSave, "quieter")
	form["temp"] = []string{"45", "warm"}
	code, _, body = post(t, h, "/servers/r730xd/curve/edit", form)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "Point 2 needs a temperature and a speed.")
	assert.Contains(t, body, `aria-invalid="true"`)
}

// TestParse covers reading a draft. Blank points are skipped. A unit after a
// number is ignored. Each problem names the first point it finds in the
// user's unit.
func TestParse(t *testing.T) {
	t.Parallel()

	field := func(temp, percent string) serverUI.PointField {
		return serverUI.PointField{Temp: temp, Percent: percent, Invalid: false}
	}

	read := parse([]serverUI.PointField{field("40 °F", "10%"), field("", ""), field("50", "20")}, "°F")
	assert.Empty(t, read.problem)
	assert.Equal(t, []chart.CurvePoint{{Temp: 40, Percent: 10}, {Temp: 50, Percent: 20}}, read.points)

	for _, test := range []struct {
		fields  []serverUI.PointField
		problem string
		invalid int
	}{
		{[]serverUI.PointField{field("40", "10"), field("40", "20")}, "Point 2 at 40 °F is not warmer than 40 °F.", 1},
		{[]serverUI.PointField{field("40", "120"), field("50", "20")}, "Point 1 is 120 %. A speed is 0 to 100 %.", 0},
		{[]serverUI.PointField{field("40", "10"), field("", "20")}, "Point 2 needs a temperature and a speed.", 1},
		{[]serverUI.PointField{field("40", "10"), field("50", "NaN")}, "Point 2 needs a temperature and a speed.", 1},
		{[]serverUI.PointField{field("40", "10")}, "A curve needs at least two points.", -1},
	} {
		read = parse(test.fields, "°F")
		assert.Equal(t, test.problem, read.problem)
		assert.Equal(t, test.invalid, read.invalid, test.problem)
	}

	assert.Equal(t, serverUI.PointField{Temp: "40", Percent: "20", Invalid: false}, addedPoint(nil))
	assert.Equal(t, "40", addedPoint([]serverUI.PointField{field("x", "y")}).Temp, "a point that does not read")
}
