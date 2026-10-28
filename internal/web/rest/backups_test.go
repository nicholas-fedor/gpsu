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
	"github.com/nicholas-fedor/gpsu/internal/backup"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/retention"
	"github.com/nicholas-fedor/gpsu/internal/store"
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

	New(&Deps{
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
		Return(refusal.Newf(backup.ErrInvalidPlan, "choose how many backups to keep from the list")).Once()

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

// retentionHarness returns the API with the history's retention for a
// caller of a role.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *harness: the harness.
//   - *mocks.MockRetention: the retention's keeper.
func retentionHarness(t *testing.T, role auth.Role) (*harness, *mocks.MockRetention) {
	t.Helper()

	h := newHarness(t, role)
	kept := mocks.NewMockRetention(t)
	h.app = fiber.New()

	v1 := h.app.Group(Prefix, func(c fiber.Ctx) error {
		authz.SetCaller(c, &h.caller)

		return c.Next()
	})

	New(&Deps{
		Access: h.access, Charts: h.charts, Dashboards: h.boards, History: h.history, Overrides: h.overrides,
		Defaults: h.defaults, Curves: h.curves, Users: h.users, Log: h.log, Live: h.hub, Retention: kept,
	}).Register(v1)

	return h, kept
}

// TestRetentionRoutes covers the history's retention. An admin reads it and
// replaces it. A retention that does not read or is not a choice is refused
// with what to fix. Other roles are refused.
func TestRetentionRoutes(t *testing.T) {
	t.Parallel()

	h, kept := retentionHarness(t, auth.RoleAdmin)
	saved := store.Retention{Raw: 72 * time.Hour, Rollup: 17520 * time.Hour}
	kept.EXPECT().Retention(mock.Anything).Return(retention.Default(), nil)
	kept.EXPECT().Save(mock.Anything, "admin", saved).Return(nil).Once()
	kept.EXPECT().Save(mock.Anything, "admin", mock.Anything).
		Return(refusal.Newf(retention.ErrInvalid, "choose how long each reading stays from the list")).Once()

	code, body := h.do(t, http.MethodGet, "/api/v1/settings/history", "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"raw":"336h","rollup":"9600h"}`, body)

	code, body = h.do(t, http.MethodPut, "/api/v1/settings/history", `{"raw":"72h","rollup":"17520h"}`)
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"raw":"72h","rollup":"17520h"}`, body)

	code, body = h.do(t, http.MethodPut, "/api/v1/settings/history", `{"raw":"5h","rollup":"9600h"}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "choose how long each reading stays from the list")
	assert.NotContains(t, body, "retention:")

	code, body = h.do(t, http.MethodPut, "/api/v1/settings/history", `{"raw":"soon","rollup":"9600h"}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "enter each retention as a duration such as 336h")

	code, body = h.do(t, http.MethodPut, "/api/v1/settings/history", `{"unknown":1}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "the body must be a history retention")

	operator, _ := retentionHarness(t, auth.RoleOperator)
	code, _ = operator.do(t, http.MethodGet, "/api/v1/settings/history", "")
	assert.Equal(t, http.StatusForbidden, code)
}

// TestRetentionRoutesFail covers a retention that cannot be read or saved.
func TestRetentionRoutesFail(t *testing.T) {
	t.Parallel()

	h, kept := retentionHarness(t, auth.RoleAdmin)
	kept.EXPECT().Retention(mock.Anything).Return(store.Retention{}, errBroken).Once()
	kept.EXPECT().Save(mock.Anything, "admin", mock.Anything).Return(errBroken).Once()

	for _, method := range []string{http.MethodGet, http.MethodPut} {
		code, _ := h.do(t, method, "/api/v1/settings/history", `{"raw":"336h","rollup":"9600h"}`)
		assert.Equal(t, http.StatusInternalServerError, code, method)
	}
}
