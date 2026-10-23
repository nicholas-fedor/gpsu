// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// TestMe covers the signed-in user's answer. It says who they are and how they
// signed in. It also says what their role may do.
func TestMe(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)

	code, body := h.do(t, http.MethodGet, "/api/v1/me", "")
	require.Equal(t, http.StatusOK, code)

	var me Me

	require.NoError(t, json.Unmarshal([]byte(body), &me))
	assert.Equal(t, "Sam", me.User.Name)
	assert.Equal(t, access.DefaultPolicy(auth.RoleViewer), me.Access)
	assert.False(t, me.ReadOnly)
}

// TestServerStatus covers a server's status. It holds the latest sample and
// the override. For a role that may not see who set the override, it leaves
// that out. An unknown server is refused.
func TestServerStatus(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	override := &control.Override{Expires: time.Unix(5000, 0), Actor: "nick", Kind: control.OverrideFixed, Percent: 40}
	h.overrides.EXPECT().Get("r730xd").Return(override)

	code, body := h.do(t, http.MethodGet, "/api/v1/servers/r730xd", "")
	require.Equal(t, http.StatusOK, code)

	var status ServerStatus

	require.NoError(t, json.Unmarshal([]byte(body), &status))
	require.NotNil(t, status.Latest)
	assert.Equal(t, control.ModeManual, status.Latest.Mode)
	require.NotNil(t, status.Override)
	assert.Empty(t, status.Override.Actor)
	assert.Equal(t, "nick", override.Actor, "the stored override keeps its actor")

	code, body = h.do(t, http.MethodGet, "/api/v1/servers", "")
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"r730xd"`)

	code, _ = h.do(t, http.MethodGet, "/api/v1/servers/r720", "")
	assert.Equal(t, http.StatusNotFound, code)
}

// TestHistory covers a server's history. It returns raw ticks by default. It
// returns summaries past a day or when asked. Bad spans and resolutions are refused.
func TestHistory(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleAdmin)
	h.history.EXPECT().Samples(mock.Anything, mock.Anything).Return([]store.Point{}, nil).Once()
	h.history.EXPECT().Rollups(mock.Anything, mock.Anything).Return([]store.Point{}, nil).Once()
	h.history.EXPECT().Samples(mock.Anything, mock.Anything).Return(nil, errBroken).Once()

	code, body := h.do(t, http.MethodGet, "/api/v1/servers/r730xd/history", "")
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"resolution":"raw"`)

	code, body = h.do(t, http.MethodGet,
		"/api/v1/servers/r730xd/history?from=2026-01-01T00:00:00Z&to=2026-01-03T00:00:00Z", "")
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"resolution":"5m"`)

	code, _ = h.do(t, http.MethodGet, "/api/v1/servers/r730xd/history", "")
	assert.Equal(t, http.StatusInternalServerError, code)

	for target, want := range map[string]int{
		"/api/v1/servers/r730xd/history?resolution=1m":                                     http.StatusBadRequest,
		"/api/v1/servers/r730xd/history?from=yesterday":                                    http.StatusBadRequest,
		"/api/v1/servers/r730xd/history?to=tomorrow":                                       http.StatusBadRequest,
		"/api/v1/servers/r720/history":                                                     http.StatusNotFound,
		"/api/v1/servers/r730xd/history?from=2027-01-01T00:00:00Z&to=2026-01-01T00:00:00Z": http.StatusBadRequest,
	} {
		code, _ = h.do(t, http.MethodGet, target, "")
		assert.Equal(t, want, code, target)
	}
}

// TestAuditLog covers the audit log. Only admins read it. The limit is kept
// in bounds. A failed read is reported.
func TestAuditLog(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleAdmin)
	h.history.EXPECT().Events(mock.Anything, maxAuditLimit).Return([]store.Event{}, nil).Once()
	h.history.EXPECT().Events(mock.Anything, 1).Return(nil, errBroken).Once()

	code, _ := h.do(t, http.MethodGet, "/api/v1/audit?limit=99999", "")
	assert.Equal(t, http.StatusOK, code)

	code, _ = h.do(t, http.MethodGet, "/api/v1/audit?limit=0", "")
	assert.Equal(t, http.StatusInternalServerError, code)

	code, _ = newHarness(t, auth.RoleOperator).do(t, http.MethodGet, "/api/v1/audit", "")
	assert.Equal(t, http.StatusForbidden, code)
}

// TestEventsClosing covers the event stream refused once the live state has
// closed for shutdown.
func TestEventsClosing(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	h.hub.Close()

	code, _ := h.do(t, http.MethodGet, "/api/v1/events", "")
	assert.Equal(t, http.StatusServiceUnavailable, code)
}
