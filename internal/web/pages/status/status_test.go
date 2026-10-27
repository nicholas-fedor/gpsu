// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/status"
	"github.com/nicholas-fedor/gpsu/internal/store"
	gpsuUsers "github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/status/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// serve draws the page for a caller of a role from a report.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//   - report: the report, or nil when the page is not drawn.
//
// Returns:
//   - pagetest.Reply: the response.
func serve(t *testing.T, role auth.Role, report *status.Report) pagetest.Reply {
	t.Helper()

	h := pagetest.New(t, role)
	reporter := mocks.NewMockReporter(t)

	if report != nil {
		reporter.EXPECT().Report(mock.Anything).Return(*report)
	}

	New(Deps{Frame: h.Frame, Status: reporter}).Register(h.Router())

	return h.Get(t, "/status")
}

// TestShow covers the Status page. Each server's BMC shows its address, its
// session, and its read time. The services show their health. Retention
// shows as kept. The startup settings show as gpsu started with them.
func TestShow(t *testing.T) {
	t.Parallel()

	reply := serve(t, auth.RoleAdmin, &status.Report{
		Info: status.Info{
			Started: time.Now().Add(-(50*time.Hour + 30*time.Minute)), Version: "v0.4.0", Commit: "2f9c1e7",
			MetricsListen: ":9465", Driver: "sqlite", Issuer: "https://auth.example.com", Startup: []config.Setting{{Name: "GPSU_STORE_PATH", Value: "/data/gpsu.db"}},
		},
		Retention: store.Retention{Raw: 14 * 24 * time.Hour, Rollup: 400 * 24 * time.Hour},
		Servers: []status.Server{{
			Name: "r730xd", Address: "192.0.2.120",
			Connection: status.Connection{Reads: 360, Errors: 2, ReadP95: 38 * time.Millisecond},
		}},
		DatabaseLatency: 2 * time.Millisecond,
	})
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"gpsu v0.4.0 (2f9c1e7) · up 2 days 2 h", "192.0.2.120", ">Open<", "38 ms p95", "Curve · 12%",
		"sqlite · answered in 2 ms", ">Healthy<", ">Ready<", ":9465 · /metrics", "https://auth.example.com",
		"14 days", "400 days", "Startup settings", "GPSU_STORE_PATH", "/data/gpsu.db",
	} {
		assert.Contains(t, reply.Body, part)
	}
}

// TestShowTrouble covers a page with trouble. An unreachable database and
// a server without a recent success both stand out. Sign-in shows as off.
func TestShowTrouble(t *testing.T) {
	t.Parallel()

	reply := serve(t, auth.RoleAdmin, &status.Report{
		Info: status.Info{Driver: "postgres"}, DatabaseError: "connection refused", Stale: []string{pagetest.Server},
		Servers: []status.Server{{Name: pagetest.Server, Connection: status.Connection{Reads: 3, Stale: true}}},
	})
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"postgres · connection refused", ">Unreachable<", "Not reporting: " + pagetest.Server, ">Not ready<",
		"No recent success", "Local accounts sign in without one.",
	} {
		assert.Contains(t, reply.Body, part)
	}
}

// TestShowAdminsOnly covers the page's guard and a failure to read the caller's
// preferences.
func TestShowAdminsOnly(t *testing.T) {
	t.Parallel()

	assert.Equal(t, http.StatusForbidden, serve(t, auth.RoleOperator, nil).Status)

	h := pagetest.New(t, auth.RoleAdmin)
	h.Users.ExpectedCalls = nil
	h.Users.EXPECT().Preferences(mock.Anything, "admin").Return(gpsuUsers.Preferences{}, errors.New("gone"))
	New(Deps{Frame: h.Frame, Status: mocks.NewMockReporter(t)}).Register(h.Router())

	assert.Equal(t, http.StatusInternalServerError, h.Get(t, "/status").Status)
}

// TestHelpers covers retention names, read times, sessions, and uptime.
func TestHelpers(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "–", days(0))
	assert.Equal(t, "1 day", days(24*time.Hour))
	assert.Equal(t, "12h0m0s", days(12*time.Hour))

	assert.Equal(t, "–", readTime(&status.Connection{}))
	assert.Equal(t, "1.2 s p95", readTime(&status.Connection{Reads: 1, ReadP95: 1200 * time.Millisecond}))

	for connection, want := range map[status.Connection]string{
		{Reads: 1, Stale: true}: "No recent success", {Reads: 1, Failing: true}: "Failing",
		{Stale: true}: "Waiting", {Reads: 1}: "Open",
	} {
		state, _ := sessionOf(&connection)
		assert.Equal(t, want, state)
	}

	_, tone := sessionOf(&status.Connection{Reads: 1, Failing: true})
	assert.Equal(t, ui.ToneWarn, tone)

	assert.Equal(t, "3 h 20 min", uptime(3*time.Hour+20*time.Minute))
	assert.Equal(t, "5 min", uptime(5*time.Minute))
}

// TestShowLocalSignIn covers a gpsu without an identity provider. Local
// accounts sign in without one, and the page says so.
func TestShowLocalSignIn(t *testing.T) {
	t.Parallel()

	reply := serve(t, auth.RoleAdmin, &status.Report{Info: status.Info{Driver: "sqlite"}})
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "Local accounts sign in without one.")
}
