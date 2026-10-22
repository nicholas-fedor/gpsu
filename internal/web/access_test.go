// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
	"github.com/nicholas-fedor/gpsu/internal/web/rest/mocks"
)

// TestAccessSettings covers the Access page's API: admins read, change, and
// reset it, invalid changes are refused, and no one else may touch it.
func TestAccessSettings(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	admin := tokenFor(t, fix, "admin", "a", "admins")
	viewer := tokenFor(t, fix, "viewer", "v", "viewers")

	response, body := fix.do(t, http.MethodGet, "/api/v1/access", admin)
	require.Equal(t, http.StatusOK, response.StatusCode, body)

	var table access.Table

	decode(t, body, &table)
	assert.False(t, table.Changed)
	assert.Equal(t, access.DefaultLimits(), table.Limits)

	code, body := send(t, fix, http.MethodPut, "/api/v1/access",
		`{"roles":{"admin":{"grants":{"seeConnection":false}}}}`, admin)
	assert.Equal(t, http.StatusBadRequest, code, body)

	code, _ = send(t, fix, http.MethodPut, "/api/v1/access", `{"roles":[]}`, admin)
	assert.Equal(t, http.StatusBadRequest, code)

	code, body = send(t, fix, http.MethodPut, "/api/v1/access",
		`{"roles":{"viewer":{"grants":{"seeConnection":true}}}}`, admin)
	require.Equal(t, http.StatusOK, code, body)
	decode(t, body, &table)
	assert.True(t, table.Changed)
	assert.True(t, table.Policies[0].Can(access.SeeConnection))

	response, body = fix.do(t, http.MethodGet, "/api/v1/me", viewer)
	require.Equal(t, http.StatusOK, response.StatusCode)

	var me rest.Me

	decode(t, body, &me)
	assert.True(t, me.Access.Can(access.SeeConnection), "the change applies to the next request")

	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		code, _ = send(t, fix, method, "/api/v1/access", `{}`, viewer)
		assert.Equal(t, http.StatusForbidden, code, method)
	}

	code, body = send(t, fix, http.MethodDelete, "/api/v1/access", "", admin)
	require.Equal(t, http.StatusOK, code)
	decode(t, body, &table)
	assert.False(t, table.Changed)
}

// TestAccessFailures covers the Access page's API when the settings cannot
// be read or written.
func TestAccessFailures(t *testing.T) {
	t.Parallel()

	failing := mocks.NewMockAccess(t)
	fix := newFixture(t, func(deps *Deps) { deps.Access = failing })
	admin := tokenFor(t, fix, "admin", "a", "admins")

	broken := errors.New("database gone")
	failing.EXPECT().Table(mock.Anything).Return(access.Table{}, broken)
	failing.EXPECT().Save(mock.Anything, "admin", mock.Anything).Return(broken)
	failing.EXPECT().Reset(mock.Anything, "admin").Return(broken)

	response, _ := fix.do(t, http.MethodGet, "/api/v1/access", admin)
	assert.Equal(t, http.StatusInternalServerError, response.StatusCode)

	code, _ := send(t, fix, http.MethodPut, "/api/v1/access", `{}`, admin)
	assert.Equal(t, http.StatusInternalServerError, code)

	code, _ = send(t, fix, http.MethodDelete, "/api/v1/access", "", admin)
	assert.Equal(t, http.StatusInternalServerError, code)
}

// TestReadOnlyToken covers a personal API token that may only read: reads
// pass, and anything that changes something is refused before it runs.
func TestReadOnlyToken(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	admin := tokenFor(t, fix, "admin", "a", "admins")
	operator := tokenFor(t, fix, "operator", "o", "operators")

	fix.do(t, http.MethodGet, "/api/v1/me", admin)

	code, body := send(t, fix, http.MethodPut, "/api/v1/access",
		`{"roles":{"operator":{"grants":{"createTokens":true}}}}`, admin)
	require.Equal(t, http.StatusOK, code, body)

	code, body = send(t, fix, http.MethodPost, "/api/v1/users/me/tokens", `{"name":"ci","duration":"1h"}`, operator)
	require.Equal(t, http.StatusCreated, code, body)

	var created rest.CreatedToken

	decode(t, body, &created)

	personal := http.Header{"Authorization": {"Bearer " + created.Secret}}

	response, body := fix.do(t, http.MethodGet, "/api/v1/me", personal)
	require.Equal(t, http.StatusOK, response.StatusCode)

	var me rest.Me

	decode(t, body, &me)
	assert.True(t, me.ReadOnly)

	code, body = send(t, fix, http.MethodPut, "/api/v1/servers/r730xd/override",
		`{"kind":"fixed","percent":40,"duration":"30m"}`, personal)
	assert.Equal(t, http.StatusForbidden, code)
	assert.JSONEq(t, `{"error":"this personal API token may only read"}`, body)

	code, body = send(t, fix, http.MethodPut, "/api/v1/access",
		`{"roles":{"operator":{"grants":{"createTokens":true},"tokenAccess":"role"}}}`, admin)
	require.Equal(t, http.StatusOK, code, body)

	code, body = send(t, fix, http.MethodPut, "/api/v1/servers/r730xd/override",
		`{"kind":"fixed","percent":40,"duration":"30m"}`, personal)
	assert.Equal(t, http.StatusOK, code, body)
}

// TestHandToIDRAC covers the hand-off: viewers may not until an admin lets
// them, and even then may not set a fixed speed.
func TestHandToIDRAC(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	admin := tokenFor(t, fix, "admin", "a", "admins")
	viewer := tokenFor(t, fix, "viewer", "v", "viewers")
	handOff := `{"kind":"auto","percent":0,"duration":"1h"}`

	fix.do(t, http.MethodGet, "/api/v1/me", admin)

	code, _ := send(t, fix, http.MethodPut, "/api/v1/servers/r730xd/override", handOff, viewer)
	assert.Equal(t, http.StatusForbidden, code)

	code, body := send(t, fix, http.MethodPut, "/api/v1/access",
		`{"roles":{"viewer":{"grants":{"handToIdrac":true}}}}`, admin)
	require.Equal(t, http.StatusOK, code, body)

	code, body = send(t, fix, http.MethodPut, "/api/v1/servers/r730xd/override", handOff, viewer)
	require.Equal(t, http.StatusOK, code, body)

	var override control.Override

	decode(t, body, &override)
	assert.Equal(t, control.OverrideAuto, override.Kind)

	code, _ = send(t, fix, http.MethodPut, "/api/v1/servers/r730xd/override",
		`{"kind":"fixed","percent":40,"duration":"30m"}`, viewer)
	assert.Equal(t, http.StatusForbidden, code)
}

// TestOverrideActorHidden covers who set an override: shown to roles that
// may see it, and left out for the rest.
func TestOverrideActorHidden(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	operator := tokenFor(t, fix, "operator", "o", "operators")
	viewer := tokenFor(t, fix, "viewer", "v", "viewers")

	code, body := send(t, fix, http.MethodPut, "/api/v1/servers/r730xd/override",
		`{"kind":"fixed","percent":40,"duration":"30m"}`, operator)
	require.Equal(t, http.StatusOK, code, body)

	for header, actor := range map[*http.Header]string{&operator: "operator", &viewer: ""} {
		response, body := fix.do(t, http.MethodGet, "/api/v1/servers/r730xd", *header)
		require.Equal(t, http.StatusOK, response.StatusCode)

		var status rest.ServerStatus

		decode(t, body, &status)
		require.NotNil(t, status.Override)
		assert.Equal(t, actor, status.Override.Actor)
		assert.Equal(t, control.OverrideFixed, status.Override.Kind)
	}

	assert.Equal(t, "operator", fix.app.deps.Overrides.Get("r730xd").Actor, "the stored override keeps its actor")
}

// TestHistoryRange covers the longest range: a viewer's history starts no
// earlier than a day ago, and an admin's is not cut.
func TestHistoryRange(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	week := time.Now().Add(-7 * 24 * time.Hour).UTC().Format(time.RFC3339)

	for groups, earliest := range map[string]time.Duration{"viewers": 24 * time.Hour, "admins": 7 * 24 * time.Hour} {
		response, body := fix.do(t, http.MethodGet, "/api/v1/servers/r730xd/history?from="+week,
			fix.bearer(t, groups))
		require.Equal(t, http.StatusOK, response.StatusCode, body)

		var page rest.HistoryPage

		decode(t, body, &page)
		assert.WithinDuration(t, time.Now().Add(-earliest), page.From, time.Minute, groups)
	}

	code, body := send(t, fix, http.MethodPut, "/api/v1/access",
		`{"roles":{"viewer":{"grants":{"chartReadings":false}}}}`, fix.bearer(t, "admins"))
	require.Equal(t, http.StatusOK, code, body)

	response, _ := fix.do(t, http.MethodGet, "/api/v1/servers/r730xd/history", fix.bearer(t, "viewers"))
	assert.Equal(t, http.StatusForbidden, response.StatusCode)
}
