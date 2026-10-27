// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/backup"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/rest/mocks"
)

// plansHarness returns the API with the backup plan for a caller of a role.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *harness: the harness.
//   - *mocks.MockBackupPlans: the plan's keeper.
func plansHarness(t *testing.T, role auth.Role) (*harness, *mocks.MockBackupPlans) {
	t.Helper()

	h := newHarness(t, role)
	plans := mocks.NewMockBackupPlans(t)
	h.app = fiber.New()

	v1 := h.app.Group(Prefix, func(c fiber.Ctx) error {
		authz.SetCaller(c, &h.caller)

		return c.Next()
	})

	New(Deps{
		Access: h.access, Charts: h.charts, Dashboards: h.boards, History: h.history, Overrides: h.overrides,
		Defaults: h.defaults, Curves: h.curves, Users: h.users, Log: h.log, Live: h.hub, BackupPlans: plans,
	}).Register(v1)

	return h, plans
}

// TestBackupPlanRoutes covers the backup plan. An admin reads it and
// replaces it. A plan that does not read or that the planner refuses is
// refused with what to fix. Other roles are refused.
func TestBackupPlanRoutes(t *testing.T) {
	t.Parallel()

	h, plans := plansHarness(t, auth.RoleAdmin)
	saved := backup.Plan{At: util.TimeOfDay{Hour: 1, Minute: 30}, Keep: 30, Daily: false}
	plans.EXPECT().Plan(mock.Anything).Return(backup.DefaultPlan(), nil)
	plans.EXPECT().Save(mock.Anything, "admin", saved).Return(nil).Once()
	plans.EXPECT().Save(mock.Anything, "admin", mock.Anything).
		Return(fmt.Errorf("%w: choose how many backups to keep from the list", backup.ErrInvalidPlan)).Once()

	code, body := h.do(t, http.MethodGet, "/api/v1/settings/backups", "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"at":"03:00","keep":14,"daily":true}`, body)

	code, body = h.do(t, http.MethodPut, "/api/v1/settings/backups", `{"at":"01:30","keep":30,"daily":false}`)
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"at":"01:30","keep":30,"daily":false}`, body)

	code, body = h.do(t, http.MethodPut, "/api/v1/settings/backups", `{"at":"01:30","keep":5,"daily":true}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "choose how many backups to keep from the list")
	assert.NotContains(t, body, "backup:")

	for _, garbled := range []string{`{"at":"noon","keep":14}`, `{"unknown":1}`} {
		code, body = h.do(t, http.MethodPut, "/api/v1/settings/backups", garbled)
		assert.Equal(t, http.StatusBadRequest, code, garbled)
		assert.Contains(t, body, "the body must be a backup plan", garbled)
	}

	operator, _ := plansHarness(t, auth.RoleOperator)
	code, _ = operator.do(t, http.MethodGet, "/api/v1/settings/backups", "")
	assert.Equal(t, http.StatusForbidden, code)
}

// TestBackupPlanRoutesFail covers a plan that cannot be read or saved.
func TestBackupPlanRoutesFail(t *testing.T) {
	t.Parallel()

	h, plans := plansHarness(t, auth.RoleAdmin)
	plans.EXPECT().Plan(mock.Anything).Return(backup.Plan{}, errBroken).Once()
	plans.EXPECT().Save(mock.Anything, "admin", mock.Anything).Return(errBroken).Once()

	for _, method := range []string{http.MethodGet, http.MethodPut} {
		code, _ := h.do(t, method, "/api/v1/settings/backups", `{"at":"03:00","keep":14,"daily":true}`)
		assert.Equal(t, http.StatusInternalServerError, code, method)
	}
}
