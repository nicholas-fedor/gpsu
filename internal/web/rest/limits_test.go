// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"net/http"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/rest/mocks"
)

// limitsHarness returns the API with the limits on signing in for a caller
// of a role.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *harness: the harness.
//   - *mocks.MockLimits: the limits.
func limitsHarness(t *testing.T, role auth.Role) (*harness, *mocks.MockLimits) {
	t.Helper()

	h := newHarness(t, role)
	limits := mocks.NewMockLimits(t)
	h.app = fiber.New()

	v1 := h.app.Group(Prefix, func(c fiber.Ctx) error {
		authz.SetCaller(c, &h.caller)

		return c.Next()
	})

	New(&Deps{
		Access: h.access, Charts: h.charts, Dashboards: h.boards, History: h.history, Overrides: h.overrides,
		Defaults: h.defaults, Curves: h.curves, Users: h.users, Log: h.log, Live: h.hub, Limits: limits,
	}).Register(v1)

	return h, limits
}

// TestLimitsRoutes covers the limits on signing in. An admin reads what is
// set and in force. An admin saves them and resets them. A value that does
// not read or falls outside its bounds is refused with what to fix. Other
// roles are refused.
func TestLimitsRoutes(t *testing.T) {
	t.Parallel()

	h, limits := limitsHarness(t, auth.RoleAdmin)
	set := signin.Limits{IdleTimeout: 2 * time.Hour, Failures: 3, RequireSecondFactor: true}
	limits.EXPECT().Set(mock.Anything).Return(set, nil)
	limits.EXPECT().Limits(mock.Anything).Return(signin.Defaults(), nil)
	limits.EXPECT().Save(mock.Anything, "admin", &set).Return(nil).Once()
	limits.EXPECT().Save(mock.Anything, "admin", mock.Anything).
		Return(refusal.Newf(signin.ErrInvalid, "the idle timeout must be from 5m to 720h")).Once()
	limits.EXPECT().Reset(mock.Anything, "admin").Return(nil).Once()

	code, body := h.do(t, http.MethodGet, "/api/v1/settings/sign-in-limits", "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"set":{"idleTimeout":"2h","failures":3,"requireSecondFactor":true},"inForce":{"idleTimeout":"12h",
		"sessionLength":"168h","firstWait":"30s","longestWait":"15m","failures":5}}`, body)

	code, _ = h.do(t, http.MethodPut, "/api/v1/settings/sign-in-limits",
		`{"idleTimeout":"2h","failures":3,"requireSecondFactor":true}`)
	assert.Equal(t, http.StatusOK, code)

	code, body = h.do(t, http.MethodPut, "/api/v1/settings/sign-in-limits", `{"idleTimeout":"1m"}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "the idle timeout must be from 5m to 720h")
	assert.NotContains(t, body, "signin:")

	code, body = h.do(t, http.MethodPut, "/api/v1/settings/sign-in-limits", `{"firstWait":"soon"}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "enter the first wait as a duration such as 12h")

	code, _ = h.do(t, http.MethodPut, "/api/v1/settings/sign-in-limits", `{"unknown":1}`)
	assert.Equal(t, http.StatusBadRequest, code)

	code, _ = h.do(t, http.MethodDelete, "/api/v1/settings/sign-in-limits", "")
	assert.Equal(t, http.StatusOK, code)

	operator, _ := limitsHarness(t, auth.RoleOperator)
	code, _ = operator.do(t, http.MethodGet, "/api/v1/settings/sign-in-limits", "")
	assert.Equal(t, http.StatusForbidden, code)
}

// TestLimitsRoutesFail covers limits that cannot be read, saved, or reset.
func TestLimitsRoutesFail(t *testing.T) {
	t.Parallel()

	h, limits := limitsHarness(t, auth.RoleAdmin)
	limits.EXPECT().Set(mock.Anything).Return(signin.Limits{}, errBroken).Once()
	limits.EXPECT().Set(mock.Anything).Return(signin.Limits{}, nil).Once()
	limits.EXPECT().Limits(mock.Anything).Return(signin.Limits{}, errBroken).Once()
	limits.EXPECT().Save(mock.Anything, "admin", mock.Anything).Return(errBroken).Once()
	limits.EXPECT().Reset(mock.Anything, "admin").Return(errBroken).Once()

	for _, method := range []string{http.MethodGet, http.MethodGet, http.MethodPut, http.MethodDelete} {
		code, _ := h.do(t, method, "/api/v1/settings/sign-in-limits", `{}`)
		assert.Equal(t, http.StatusInternalServerError, code, method)
	}
}
