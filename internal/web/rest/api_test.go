// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/users"
	usermocks "github.com/nicholas-fedor/gpsu/internal/users/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/rest/mocks"
)

// logger collects warnings.
type logger struct {
	// warnings receives each warning's message.
	warnings chan string
}

// harness is the API behind a stand-in for the web server's
// authentication. Mocks stand in for everything it consumes.
type harness struct {
	// app serves the API.
	app *fiber.App

	// access is the access settings.
	access *mocks.MockAccess

	// charts is the series and readings.
	charts *mocks.MockCharts

	// boards is the dashboards.
	boards *mocks.MockDashboards

	// history is the stored history.
	history *mocks.MockHistory

	// overrides is the overrides.
	overrides *mocks.MockOverrides

	// defaults are the override choices.
	defaults *mocks.MockDefaults

	// curves are the servers' curves.
	curves *mocks.MockCurves

	// users is the users.
	users *usermocks.MockManager

	// hub is the live state of one server.
	hub *live.Hub

	// log is the logger.
	log logger

	// caller is who every request comes from.
	caller users.Caller
}

// errBroken is a dependency's failure.
var errBroken = errors.New("database gone")

// Debug discards a message.
func (logger) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (logger) Info(context.Context, string, ...any) {}

// Warn records a message.
//
// Parameters:
//   - msg: the message.
func (l logger) Warn(_ context.Context, msg string, _ ...any) {
	l.warnings <- msg
}

// newHarness returns the API for a caller of a role who signed in with a
// browser. The latest sample for r730xd is a curve at 12%.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *harness: the harness.
func newHarness(t *testing.T, role auth.Role) *harness {
	t.Helper()

	h := &harness{
		app: fiber.New(), access: mocks.NewMockAccess(t), charts: mocks.NewMockCharts(t),
		boards: mocks.NewMockDashboards(t), history: mocks.NewMockHistory(t), overrides: mocks.NewMockOverrides(t),
		defaults: mocks.NewMockDefaults(t), curves: mocks.NewMockCurves(t), users: usermocks.NewMockManager(t), hub: live.New([]live.Server{{Name: "r730xd", IntervalSeconds: 10}}),
		log: logger{warnings: make(chan string, 4)},
		caller: users.Caller{
			Access: access.DefaultPolicy(role), Via: users.ViaBrowser, LoginID: "login", TokenID: "",
			User: users.User{Subject: string(role), Name: "Sam", Role: role}, ReadOnly: false,
		},
	}

	h.hub.Record("r730xd", &control.Sample{
		Time: time.Unix(1000, 0), Mode: control.ModeManual,
		Command: control.Command{Reason: "", Mode: control.ModeManual, Percent: 12, Send: true},
	})

	v1 := h.app.Group("/api/v1", func(c fiber.Ctx) error {
		authz.SetCaller(c, &h.caller)

		return c.Next()
	})

	New(&Deps{
		Access: h.access, Charts: h.charts, Dashboards: h.boards, History: h.history, Overrides: h.overrides,
		Defaults: h.defaults, Curves: h.curves, Users: h.users, Log: h.log, Live: h.hub,
	}).Register(v1)

	return h
}

// do sends a request with a JSON body. An empty body sends none.
//
// Parameters:
//   - t: the test.
//   - method: the method.
//   - target: the path and query.
//   - body: the body.
//
// Returns:
//   - int: the status code.
//   - string: the response body.
func (h *harness) do(t *testing.T, method, target, body string) (int, string) {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")

	response, err := h.app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second})
	require.NoError(t, err)

	defer response.Body.Close()

	read, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	return response.StatusCode, string(read)
}

// TestProfilingRoutes covers pprof under the API. Only admins reach it. They
// reach it only when it is turned on.
func TestProfilingRoutes(t *testing.T) {
	t.Parallel()

	for role, want := range map[auth.Role]int{
		auth.RoleAdmin: http.StatusOK, auth.RoleOperator: http.StatusForbidden, auth.RoleViewer: http.StatusForbidden,
	} {
		h := newHarness(t, role)
		h.app = fiber.New()

		v1 := h.app.Group(Prefix, func(c fiber.Ctx) error {
			authz.SetCaller(c, &h.caller)

			return c.Next()
		})

		New(&Deps{
			Access: h.access, Charts: h.charts, Dashboards: h.boards, History: h.history, Overrides: h.overrides,
			Defaults: h.defaults, Curves: h.curves, Users: h.users, Log: h.log, Live: h.hub, Profiling: true,
		}).Register(v1)

		code, _ := h.do(t, http.MethodGet, Prefix+"/debug/pprof/", "")
		assert.Equal(t, want, code, "%+v", role)
	}

	code, _ := newHarness(t, auth.RoleAdmin).do(t, http.MethodGet, Prefix+"/debug/pprof/", "")
	assert.Equal(t, http.StatusNotFound, code, "profiling is off unless turned on")
}
