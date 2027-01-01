// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/overview/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
	widgetsMocks "github.com/nicholas-fedor/gpsu/internal/web/pages/widgets/mocks"
)

// editFixture is the Overview with mocks of the series a widget draws.
type editFixture struct {
	fixture

	// charts is the series and readings.
	charts *widgetsMocks.MockCharts
}

// catalog is r730xd's series: its hottest CPU and its inlet.
var catalog = []charts.SeriesInfo{
	{Server: "r730xd", Metric: store.MetricCPUMax, Unit: charts.UnitCelsius, Category: charts.CategoryTemperatures, ID: 1},
	{
		Server: "r730xd", Metric: store.MetricInletTemperature, Unit: charts.UnitCelsius,
		Category: charts.CategoryTemperatures, ID: 2,
	},
}

// mine is the caller's own dashboard of two widgets.
var mine = dashboards.Dashboard{
	ID: "d1", Name: "Mine", Owner: "operator", Editable: true, Layout: dashboards.Layout{Widgets: []dashboards.Widget{
		{ID: "w1", Type: dashboards.WidgetControl, Server: "r730xd", Width: 6, Height: dashboards.HeightMedium},
		{
			ID: "w2", Type: dashboards.WidgetChart, Server: "r730xd", Width: 6, Height: dashboards.HeightMedium,
			Range: access.RangeDay, Series: []dashboards.SeriesRef{{Metric: store.MetricCPUMax, Key: ""}},
		},
	}},
}

// newEditFixture returns the Overview for a caller of a role. The caller's
// dashboard d1 is theirs to change.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *editFixture: the fixture.
func newEditFixture(t *testing.T, role auth.Role) *editFixture {
	t.Helper()

	h := &editFixture{
		page: pagetest.New(t, role), boards: mocks.NewMockDashboards(t), users: mocks.NewMockUsers(t),
		charts: widgetsMocks.NewMockCharts(t),
	}
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "d1").Return(mine, nil).Maybe()
	h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return(catalog, nil).Maybe()
	h.charts.EXPECT().Read(mock.Anything, mock.Anything, mock.Anything).Return(charts.Result{}, nil).Maybe()

	events := widgetsMocks.NewMockEvents(t)
	events.EXPECT().Events(mock.Anything, mock.Anything).Return(nil, nil).Maybe()

	h.charts.EXPECT().Control(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()

	New(Deps{
		Frame: h.page.Frame, Users: h.users, Dashboards: h.boards, Servers: func() []string { return []string{"r730xd"} },
		Widgets: widgets.Deps{Frame: h.page.Frame, Charts: h.charts, Configs: h.page.Configs, Events: events},
	}).Register(h.page.Router())

	return h
}

// step posts one step of editing d1 with a draft.
//
// Parameters:
//   - t: the test.
//   - draft: the draft the form carries.
//   - form: the form's other fields.
//
// Returns:
//   - pagetest.Reply: the response.
func (h *editFixture) step(t *testing.T, draft *dashboards.Draft, form url.Values) pagetest.Reply {
	t.Helper()

	encoded, _ := json.Marshal(draft)

	form.Set("draft", string(encoded))

	return h.page.Post(t, "/dashboards/d1/edit", form)
}

// draftOf reads the draft a page carries.
//
// Parameters:
//   - t: the test.
//   - body: the page.
//
// Returns:
//   - dashboards.Draft: the draft.
func draftOf(t *testing.T, body string) dashboards.Draft {
	t.Helper()

	found := regexp.MustCompile(`name="draft" value="([^"]*)"`).FindStringSubmatch(body)
	require.Len(t, found, 2)

	var draft dashboards.Draft
	require.NoError(t, json.Unmarshal([]byte(html.UnescapeString(found[1])), &draft))

	return draft
}

// draftOfMine returns d1 as a draft.
//
// Returns:
//   - dashboards.Draft: the draft.
func draftOfMine() dashboards.Draft {
	return dashboards.Draft{Name: mine.Name, Layout: dashboards.Layout{Widgets: append([]dashboards.Widget{},
		mine.Layout.Widgets...)}, Shared: false}
}

// TestCreate covers starting a dashboard. It opens a draft from the built-in
// layout. Nothing is stored until it is saved. Leaving the draft leaves no
// dashboard behind. Saving creates it. A role at its limit is told so.
func TestCreate(t *testing.T) {
	t.Parallel()

	h := newEditFixture(t, auth.RoleOperator)

	reply := h.page.Post(t, "/dashboards/new", url.Values{})
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/dashboards/new/edit", reply.Header.Get("Location"))

	reply = h.page.Get(t, "/dashboards/new/edit")
	require.Equal(t, http.StatusOK, reply.Status)

	draft := draftOf(t, reply.Body)
	assert.Equal(t, dashboards.Draft{
		Name: newName, Layout: dashboards.Default([]string{"r730xd"}), Shared: false,
	}, draft)
	assert.Contains(t, reply.Body, `href="/" class="btn h-11 px-4">Cancel`, "cancel returns to the Overview")
	assert.NotContains(t, reply.Body, `value="delete"`, "a draft has nothing to delete")

	post := func(op string) pagetest.Reply {
		encoded, _ := json.Marshal(draft)

		return h.page.Post(t, "/dashboards/new/edit", url.Values{"draft": {string(encoded)}, "op": {op}})
	}

	reply = post("delete-confirm")
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/", reply.Header.Get("Location"))

	h.boards.EXPECT().Create(mock.Anything, mock.Anything, draft).Return(dashboards.Dashboard{ID: "D2"}, nil).Once()
	h.boards.EXPECT().Create(mock.Anything, mock.Anything, mock.Anything).
		Return(dashboards.Dashboard{}, refusal.Newf(dashboards.ErrTooMany, "your role allows at most 5 dashboards")).Once()

	reply = post("save")
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/dashboards/D2", reply.Header.Get("Location"))

	reply = post("save")
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. Your role allows at most 5 dashboards.")
}

// TestDuplicate covers starting a dashboard from a copy of another. The draft
// takes the copy's name and the other's layout and is not shared. A
// dashboard the caller cannot see is refused.
func TestDuplicate(t *testing.T) {
	t.Parallel()

	h := newEditFixture(t, auth.RoleOperator)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "gone").Return(dashboards.Dashboard{}, dashboards.ErrNotFound)

	reply := h.page.Get(t, "/dashboards/new/edit?from=d1")
	require.Equal(t, http.StatusOK, reply.Status)

	copied := draftOfMine()
	copied.Name = dashboards.CopyName(mine.Name)
	assert.Equal(t, copied, draftOf(t, reply.Body))

	assert.Equal(t, http.StatusNotFound, h.page.Get(t, "/dashboards/new/edit?from=gone").Status)
}

// TestCreateRefused covers a role that may not build dashboards. It cannot
// start one or open a draft.
func TestCreateRefused(t *testing.T) {
	t.Parallel()

	h := newEditFixture(t, auth.RoleViewer)

	assert.Equal(t, http.StatusForbidden, h.page.Post(t, "/dashboards/new", url.Values{}).Status)
	assert.Equal(t, http.StatusForbidden, h.page.Get(t, "/dashboards/new/edit").Status)
}

// TestEdit covers opening a dashboard for editing. The page carries it as a
// draft with each widget drawn. A dashboard the caller may not change is
// refused. So is the built-in one.
func TestEdit(t *testing.T) {
	t.Parallel()

	h := newEditFixture(t, auth.RoleOperator)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "theirs").Return(dashboards.Dashboard{ID: "theirs"}, nil)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, dashboards.DefaultID).
		Return(dashboards.Dashboard{ID: dashboards.DefaultID, Editable: true}, nil)
	h.boards.EXPECT().Get(mock.Anything, mock.Anything, "gone").Return(dashboards.Dashboard{}, dashboards.ErrNotFound)

	reply := h.page.Get(t, "/dashboards/d1/edit")
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Equal(t, "Mine", draftOf(t, reply.Body).Name)
	assert.Contains(t, reply.Body, `value="edit:w2"`)
	assert.Contains(t, reply.Body, "Fan control")

	for target, want := range map[string]int{
		"/dashboards/theirs/edit": http.StatusForbidden, "/dashboards/default/edit": http.StatusForbidden,
		"/dashboards/gone/edit": http.StatusNotFound,
	} {
		assert.Equal(t, want, h.page.Get(t, target).Status, target)
	}
}

// TestStepArrange covers the steps that change the draft without saving it.
// The form's name, sharing, and sizes apply first. Widgets move and go. A
// reset brings back the built-in layout.
func TestStepArrange(t *testing.T) {
	t.Parallel()

	h := newEditFixture(t, auth.RoleOperator)
	draft := draftOfMine()

	reply := h.step(t, &draft, url.Values{
		"op": {"right:w1"}, "name": {"Renamed"}, "shared": {"true"}, "width.w2": {"12"}, "height.w2": {"l"},
	})
	require.Equal(t, http.StatusOK, reply.Status)

	stepped := draftOf(t, reply.Body)
	assert.Equal(t, "Renamed", stepped.Name)
	assert.True(t, stepped.Shared)
	require.Len(t, stepped.Layout.Widgets, 2)
	assert.Equal(t, "w2", stepped.Layout.Widgets[0].ID)
	assert.Equal(t, 12, stepped.Layout.Widgets[0].Width)
	assert.Equal(t, dashboards.HeightLarge, stepped.Layout.Widgets[0].Height)

	stepped = draftOf(t, h.step(t, &draft, url.Values{"op": {"remove:w1"}}).Body)
	assert.Len(t, stepped.Layout.Widgets, 1)

	stepped = draftOf(t, h.step(t, &draft, url.Values{"op": {"reset"}}).Body)
	assert.Equal(t, dashboards.Default([]string{"r730xd"}), stepped.Layout)

	assert.Equal(t, http.StatusBadRequest, h.page.Post(t, "/dashboards/d1/edit", url.Values{"draft": {"{"}}).Status)
}

// TestStepSave covers saving the draft. A saved draft goes back to the
// dashboard. A draft the service refuses is explained. A change the caller
// may not make is refused.
func TestStepSave(t *testing.T) {
	t.Parallel()

	h := newEditFixture(t, auth.RoleOperator)
	draft := draftOfMine()
	h.boards.EXPECT().Update(mock.Anything, mock.Anything, "d1", draft).Return(mine, nil).Once()
	h.boards.EXPECT().Update(mock.Anything, mock.Anything, "d1", mock.Anything).
		Return(dashboards.Dashboard{}, errors.Join(dashboards.ErrInvalid, errors.New("name must not be empty"))).Once()
	h.boards.EXPECT().Update(mock.Anything, mock.Anything, "d1", mock.Anything).
		Return(dashboards.Dashboard{}, dashboards.ErrForbidden).Once()

	reply := h.step(t, &draft, url.Values{"op": {"save"}})
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/dashboards/d1", reply.Header.Get("Location"))

	reply = h.step(t, &draft, url.Values{"op": {"save"}})
	require.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved.")

	assert.Equal(t, http.StatusForbidden, h.step(t, &draft, url.Values{"op": {"save"}}).Status)
}

// TestStepDelete covers deleting a dashboard. Asking shows a confirmation.
// Confirming deletes it and goes back to the Overview.
func TestStepDelete(t *testing.T) {
	t.Parallel()

	h := newEditFixture(t, auth.RoleOperator)
	draft := draftOfMine()
	h.boards.EXPECT().Delete(mock.Anything, mock.Anything, "d1").Return(nil).Once()
	h.boards.EXPECT().Delete(mock.Anything, mock.Anything, "d1").Return(dashboards.ErrNotFound).Once()

	reply := h.step(t, &draft, url.Values{"op": {"delete"}})
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "Delete Mine and its widgets?")
	assert.NotContains(t, reply.Body, `role="alert"`)

	reply = h.step(t, &draft, url.Values{"op": {"delete-confirm"}})
	require.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/", reply.Header.Get("Location"))

	assert.Equal(t, http.StatusNotFound, h.step(t, &draft, url.Values{"op": {"delete-confirm"}}).Status)
}

// TestArrange covers moving and removing a widget. It also covers a widget that
// is not there.
func TestArrange(t *testing.T) {
	t.Parallel()

	placed := func() []dashboards.Widget { return []dashboards.Widget{{ID: "a"}, {ID: "b"}, {ID: "c"}} }
	ids := func(widgets []dashboards.Widget) string {
		out := ""
		var outSb276 strings.Builder
		for _, widget := range widgets {
			outSb276.WriteString(widget.ID)
		}
		out += outSb276.String()

		return out
	}

	assert.Equal(t, "bac", ids(arrange(placed(), "left", "b")))
	assert.Equal(t, "abc", ids(arrange(placed(), "left", "a")), "the first cannot move earlier")
	assert.Equal(t, "abc", ids(arrange(placed(), "right", "c")), "the last cannot move later")
	assert.Equal(t, "ac", ids(arrange(placed(), "remove", "b")))
	assert.Equal(t, "abc", ids(arrange(placed(), "remove", "z")))
	assert.Equal(t, "Untitled", titleOf(&dashboards.Widget{}, ""))
	assert.Equal(t, "Mine", titleOf(&dashboards.Widget{Title: "Mine"}, "Built"))
	first, second := newID(), newID()
	assert.NotEqual(t, first, second)
}
