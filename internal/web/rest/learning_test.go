// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/learn"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/rest/mocks"
)

// learningHarness returns the API with the learning settings for a caller of
// a role.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *harness: the harness.
//   - *mocks.MockLearning: the settings' keeper.
func learningHarness(t *testing.T, role auth.Role) (*harness, *mocks.MockLearning) {
	t.Helper()

	h := newHarness(t, role)
	learning := mocks.NewMockLearning(t)
	h.app = fiber.New()

	v1 := h.app.Group(Prefix, func(c fiber.Ctx) error {
		authz.SetCaller(c, &h.caller)

		return c.Next()
	})

	New(&Deps{
		Access: h.access, Charts: h.charts, Dashboards: h.boards, History: h.history, Overrides: h.overrides,
		Defaults: h.defaults, Curves: h.curves, Users: h.users, Log: h.log, Live: h.hub, Learning: learning,
	}).Register(v1)

	return h, learning
}

// TestLearningRoutes covers the learning settings. An admin reads them and
// replaces them. Settings that do not read or fall outside their bounds are
// refused with what to fix. Other roles are refused.
func TestLearningRoutes(t *testing.T) {
	t.Parallel()

	h, learning := learningHarness(t, auth.RoleAdmin)
	saved := learn.Settings{
		At: util.TimeOfDay{Hour: 2, Minute: 30}, Target: 65, Margin: 5, Step: 1, WindowDays: 14, MinWindows: 6,
	}
	learning.EXPECT().Settings(mock.Anything).Return(learn.DefaultSettings(), nil)
	learning.EXPECT().SaveSettings(mock.Anything, "admin", saved).Return(nil).Once()
	learning.EXPECT().SaveSettings(mock.Anything, "admin", mock.Anything).
		Return(refusal.Newf(learn.ErrInvalidSettings, "the target must be from 40 °C to 95 °C")).Once()

	code, body := h.do(t, http.MethodGet, "/api/v1/settings/learning", "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"at":"04:00","target":70,"margin":3,"step":2,"windowDays":7,"minWindows":3}`, body)

	sent := `{"at":"02:30","target":65,"margin":5,"step":1,"windowDays":14,"minWindows":6}`

	code, body = h.do(t, http.MethodPut, "/api/v1/settings/learning", sent)
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, sent, body)

	code, body = h.do(t, http.MethodPut, "/api/v1/settings/learning", sent)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "the target must be from 40 °C to 95 °C")
	assert.NotContains(t, body, "learn:")

	code, body = h.do(t, http.MethodPut, "/api/v1/settings/learning", `{"at":"dawn"}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "the body must be learning settings")

	operator, _ := learningHarness(t, auth.RoleOperator)
	code, _ = operator.do(t, http.MethodGet, "/api/v1/settings/learning", "")
	assert.Equal(t, http.StatusForbidden, code)
}

// TestLearningRoutesFail covers settings that cannot be read or saved.
func TestLearningRoutesFail(t *testing.T) {
	t.Parallel()

	h, learning := learningHarness(t, auth.RoleAdmin)
	learning.EXPECT().Settings(mock.Anything).Return(learn.Settings{}, errBroken).Once()
	learning.EXPECT().SaveSettings(mock.Anything, "admin", mock.Anything).Return(errBroken).Once()

	for _, method := range []string{http.MethodGet, http.MethodPut} {
		code, _ := h.do(t, method, "/api/v1/settings/learning", `{"at":"04:00","target":70}`)
		assert.Equal(t, http.StatusInternalServerError, code, method)
	}
}
