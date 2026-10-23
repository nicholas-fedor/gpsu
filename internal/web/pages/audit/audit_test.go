// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package audit

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/audit/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// fixture is the Audit log page behind a harness. Mocks stand in for what it
// consumes.
type fixture struct {
	// page signs requests in and holds the frame.
	page *pagetest.Harness

	// events is the audit log.
	events *mocks.MockEvents

	// users names the users.
	users *mocks.MockUsers
}

// logged are the events the fixture's log holds with the newest first.
var logged = []store.Event{
	{ID: 3, Time: time.Unix(3000, 0), Actor: "nick", Action: "user-changed", Detail: "sam: role viewer"},
	{ID: 2, Time: time.Unix(2000, 0), Actor: store.ActorDaemon, Action: "handoff", Server: "r720", Detail: "inlet"},
	{ID: 1, Time: time.Unix(1000, 0), Actor: "gone", Action: "login-revoked", Detail: "CLI"},
}

// newFixture returns the page for a caller of a role.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T, role auth.Role) *fixture {
	t.Helper()

	h := &fixture{page: pagetest.New(t, role), events: mocks.NewMockEvents(t), users: mocks.NewMockUsers(t)}
	h.users.EXPECT().List(mock.Anything).Return([]users.User{{Subject: "nick", Name: "Nick Fedor"}}, nil).Maybe()
	h.events.EXPECT().EventValues(mock.Anything).Return([]string{"gone", "nick", store.ActorDaemon},
		[]string{"handoff", "login-revoked", "user-changed"}, nil).Maybe()

	New(Deps{Frame: h.page.Frame, Events: h.events, Users: h.users, Servers: func() []string { return []string{"r720", "r730xd"} }}).
		Register(h.page.Router())

	return h
}

// TestShow covers the Audit log page. Events list newest first with who did
// them by name. The filters offer each actor, action, and server. A page
// with more events links to them. The page counts what matches.
func TestShow(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.events.EXPECT().QueryEvents(mock.Anything, mock.MatchedBy(func(query store.EventQuery) bool {
		return query.Limit == pageSize
	})).Return(logged, nil)
	h.events.EXPECT().QueryEvents(mock.Anything, store.EventQuery{After: 3, Limit: 1}).Return(nil, nil)
	h.events.EXPECT().QueryEvents(mock.Anything, store.EventQuery{Before: 1, Limit: 1}).Return(logged[:1], nil)
	h.events.EXPECT().CountEvents(mock.Anything, mock.Anything).Return(214, nil)

	reply := h.page.Get(t, "/audit")
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"<title>Audit log · gpsu</title>", "sam: role viewer", "Nick Fedor", ">gone<", "Showing 3 of 214 events",
		`<option value="nick">Nick Fedor</option>`, `<option value="r730xd">r730xd</option>`, `href="/audit?before=1"`,
		`aria-disabled="true">Newer`, `href="/audit/export?format=csv"`, `href="/audit?event=2"`,
	} {
		assert.Contains(t, reply.Body, part)
	}
}

// TestShowFiltered covers the filters. Each one reaches the query. The dates
// cover whole days in the admin's zone. Paging and exports keep the filters. A
// date that cannot be read is dropped.
func TestShowFiltered(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.events.EXPECT().QueryEvents(mock.Anything, mock.MatchedBy(func(query store.EventQuery) bool {
		return query.Limit == pageSize && query.Actor == "nick" && query.Action == "handoff" &&
			query.Server == "r720" && query.Search == "inlet" && query.Before == 9 &&
			query.From.Equal(time.Date(2026, time.October, 14, 0, 0, 0, 0, time.Local)) && query.To.IsZero()
	})).Return(logged[1:2], nil)
	h.events.EXPECT().QueryEvents(mock.Anything, mock.MatchedBy(func(query store.EventQuery) bool {
		return query.Limit == 1
	})).Return(nil, nil)
	h.events.EXPECT().CountEvents(mock.Anything, mock.Anything).Return(1, nil)

	reply := h.page.Get(t, "/audit?q=+inlet+&action=handoff&server=r720&actor=nick&from=2026-10-14&to=bogus&before=9")
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, `name="from" value="2026-10-14"`)
	assert.Contains(t, reply.Body, `name="to" value=""`)
	assert.Contains(t, reply.Body, `before=9&amp;event=2`, "a row keeps the page it is on")
	assert.Contains(t, reply.Body,
		`href="/audit/export?action=handoff&amp;actor=nick&amp;format=csv&amp;from=2026-10-14&amp;q=inlet&amp;server=r720"`)
}

// TestShowEvent covers one event's details beside the list. An event that
// does not exist is not found.
func TestShowEvent(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.events.EXPECT().QueryEvents(mock.Anything, mock.Anything).Return(logged, nil)
	h.events.EXPECT().CountEvents(mock.Anything, mock.Anything).Return(3, nil)
	h.events.EXPECT().Event(mock.Anything, int64(3)).Return(logged[0], nil)
	h.events.EXPECT().Event(mock.Anything, int64(9)).Return(store.Event{}, store.ErrNotFound)
	h.events.EXPECT().Event(mock.Anything, int64(8)).Return(store.Event{}, errors.New("gone"))

	reply := h.page.Get(t, "/audit?event=3")
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "event 3")
	assert.Contains(t, reply.Body, `href="/audit?event=3&amp;before=4"`)
	assert.Contains(t, reply.Body, `aria-current="true"`)

	assert.Equal(t, http.StatusNotFound, h.page.Get(t, "/audit?event=9").Status)
	assert.Equal(t, http.StatusNotFound, h.page.Get(t, "/audit?event=x").Status)
	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/audit?event=8").Status)
}

// TestShowFailures covers each failing read of the page and the admin guard.
func TestShowFailures(t *testing.T) {
	t.Parallel()

	assert.Equal(t, http.StatusForbidden, newFixture(t, auth.RoleOperator).page.Get(t, "/audit").Status)

	for name, fail := range map[string]func(h *fixture){
		"query": func(h *fixture) {
			h.events.EXPECT().QueryEvents(mock.Anything, mock.Anything).Return(nil, errors.New("gone"))
		},
		"count": func(h *fixture) {
			h.events.EXPECT().QueryEvents(mock.Anything, mock.Anything).Return(nil, nil)
			h.events.EXPECT().CountEvents(mock.Anything, mock.Anything).Return(0, errors.New("gone"))
		},
		"users": func(h *fixture) {
			h.events.EXPECT().QueryEvents(mock.Anything, mock.Anything).Return(nil, nil)
			h.events.EXPECT().CountEvents(mock.Anything, mock.Anything).Return(0, nil)
			h.users.EXPECT().List(mock.Anything).Return(nil, errors.New("gone"))
		},
		"values": func(h *fixture) {
			h.events.EXPECT().QueryEvents(mock.Anything, mock.Anything).Return(nil, nil)
			h.events.EXPECT().CountEvents(mock.Anything, mock.Anything).Return(0, nil)
			h.users.EXPECT().List(mock.Anything).Return(nil, nil)
			h.events.EXPECT().EventValues(mock.Anything).Return(nil, nil, errors.New("gone"))
		},
	} {
		h := &fixture{page: pagetest.New(t, auth.RoleAdmin), events: mocks.NewMockEvents(t), users: mocks.NewMockUsers(t)}
		fail(h)
		New(Deps{Frame: h.page.Frame, Events: h.events, Users: h.users}).Register(h.page.Router())

		assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/audit").Status, name)
	}
}

// TestHelpers covers the tones of actions and the dash for no server.
func TestHelpers(t *testing.T) {
	t.Parallel()

	assert.Equal(t, ui.ToneWarn, toneOf("handoff"))
	assert.Equal(t, ui.ToneInfo, toneOf("override-set"))
	assert.Equal(t, ui.ToneCritical, toneOf("login-revoked"))
	assert.Equal(t, ui.ToneCritical, toneOf("user-disabled"))
	assert.Equal(t, ui.ToneNormal, toneOf("start"))
	assert.Equal(t, "–", serverOr(""))
	assert.Equal(t, "r720", serverOr("r720"))
}
