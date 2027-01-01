// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/rest/mocks"
)

// notificationsHarness returns the API with notification targets for a
// caller of a role.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *harness: the harness.
//   - *mocks.MockNotifications: the targets.
func notificationsHarness(t *testing.T, role auth.Role) (*harness, *mocks.MockNotifications) {
	t.Helper()

	h := newHarness(t, role)
	targets := mocks.NewMockNotifications(t)
	h.app = fiber.New()

	v1 := h.app.Group(Prefix, func(c fiber.Ctx) error {
		authz.SetCaller(c, &h.caller)

		return c.Next()
	})

	New(&Deps{
		Access: h.access, Charts: h.charts, Dashboards: h.boards, History: h.history, Overrides: h.overrides,
		Defaults: h.defaults, Curves: h.curves, Users: h.users, Log: h.log, Live: h.hub, Notifications: targets,
		Profiling: false,
	}).Register(v1)

	return h, targets
}

// phoneView is a target set in the web UI.
var phoneView = notify.View{
	Updated: time.Unix(1000, 0).UTC(), ID: "t1", Name: "phone", Display: "gotify://gotify.lan", UpdatedBy: "admin",
	MinSeverity: notify.SeverityWarning, Enabled: true, NeedsURL: false,
}

// TestTargetRoutes covers managing notification targets. An admin lists
// them, adds one, changes it, tests it, and deletes it. No answer holds a
// URL.
func TestTargetRoutes(t *testing.T) {
	t.Parallel()

	h, targets := notificationsHarness(t, auth.RoleAdmin)
	targets.EXPECT().List().Return([]notify.View{phoneView}).Once()
	targets.EXPECT().Editable().Return(true).Once()
	targets.EXPECT().Create(mock.Anything, "admin", &notify.Draft{
		URL: "gotify://gotify.lan/Aabcdefghijklmn", Name: "phone", MinSeverity: notify.SeverityWarning, Enabled: true,
	}).Return(phoneView, nil).Once()
	targets.EXPECT().Update(mock.Anything, "admin", "t1", &notify.Draft{
		URL: "", Name: "pager", MinSeverity: notify.SeverityCritical, Enabled: false,
	}).Return(phoneView, nil).Once()
	targets.EXPECT().Test(mock.Anything, "admin", "t1", &notify.Draft{
		URL: "", Name: "", MinSeverity: notify.SeverityInfo, Enabled: true,
	}).Return("gotify://gotify.lan", nil).Once()
	targets.EXPECT().Test(mock.Anything, "admin", "", &notify.Draft{
		URL: "ntfy://ntfy.sh/alerts", Name: "team", MinSeverity: notify.SeverityInfo, Enabled: true,
	}).Return("ntfy://ntfy.sh", nil).Once()
	targets.EXPECT().Delete(mock.Anything, "admin", "t1").Return(nil).Once()

	code, body := h.do(t, http.MethodGet, "/api/v1/notifications", "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"editable":true,"targets":[{"id":"t1","name":"phone","display":"gotify://gotify.lan",
		"minSeverity":"warning","enabled":true,"needsURL":false,
		"updated":"1970-01-01T00:16:40Z","updatedBy":"admin"}]}`, body)

	code, body = h.do(t, http.MethodPost, "/api/v1/notifications",
		`{"name":"phone","url":"gotify://gotify.lan/Aabcdefghijklmn","minSeverity":"warning","enabled":true}`)
	assert.Equal(t, http.StatusCreated, code)
	assert.NotContains(t, body, "Aabcdefghijklmn")

	code, _ = h.do(t, http.MethodPatch, "/api/v1/notifications/t1",
		`{"name":"pager","url":"","minSeverity":"critical","enabled":false}`)
	assert.Equal(t, http.StatusOK, code)

	code, _ = h.do(t, http.MethodPost, "/api/v1/notifications/t1/test", "")
	assert.Equal(t, http.StatusNoContent, code)

	code, _ = h.do(t, http.MethodPost, "/api/v1/notifications/test", `{"name":"team","url":"ntfy://ntfy.sh/alerts"}`)
	assert.Equal(t, http.StatusNoContent, code, "a URL is tested before it is saved")

	code, _ = h.do(t, http.MethodPost, "/api/v1/notifications/test", `{"minSeverity":"info"}`)
	assert.Equal(t, http.StatusBadRequest, code, "a test body holds only a name and a URL")

	code, _ = h.do(t, http.MethodDelete, "/api/v1/notifications/t1", "")
	assert.Equal(t, http.StatusNoContent, code)
}

// TestTargetRoutesFail covers each failure's answer: a body that is not a
// target, an unknown severity, no key, an invalid change, a target that does
// not exist, a test too soon, and a test the target refused.
func TestTargetRoutesFail(t *testing.T) {
	t.Parallel()

	h, targets := notificationsHarness(t, auth.RoleAdmin)
	targets.EXPECT().Create(mock.Anything, "admin", mock.Anything).Return(notify.View{}, notify.ErrReadOnly).Once()
	targets.EXPECT().Create(mock.Anything, "admin", mock.Anything).
		Return(notify.View{}, fmt.Errorf("%w: a name is required", notify.ErrInvalid)).Once()
	targets.EXPECT().Update(mock.Anything, "admin", "gone", mock.Anything).Return(notify.View{}, notify.ErrNotFound).Once()
	targets.EXPECT().Delete(mock.Anything, "admin", "t1").Return(errBroken).Once()
	targets.EXPECT().Test(mock.Anything, "admin", "t1", mock.Anything).Return("", notify.ErrTooSoon).Once()
	targets.EXPECT().Test(mock.Anything, "admin", "t1", mock.Anything).
		Return("", errors.New("server responded with 401")).Once()

	valid := `{"name":"x","url":"","minSeverity":"info","enabled":true}`

	for _, test := range []struct {
		method, path, body string
		want               int
	}{
		{method: http.MethodPost, path: "/api/v1/notifications", body: `{"bogus":1}`, want: http.StatusBadRequest},
		{method: http.MethodPost, path: "/api/v1/notifications", body: `{"minSeverity":"loud"}`, want: http.StatusBadRequest},
		{method: http.MethodPost, path: "/api/v1/notifications", body: valid, want: http.StatusConflict},
		{method: http.MethodPost, path: "/api/v1/notifications", body: valid, want: http.StatusBadRequest},
		{method: http.MethodPatch, path: "/api/v1/notifications/gone", body: valid, want: http.StatusNotFound},
		{method: http.MethodDelete, path: "/api/v1/notifications/t1", want: http.StatusInternalServerError},
		{method: http.MethodPost, path: "/api/v1/notifications/t1/test", want: http.StatusTooManyRequests},
		{method: http.MethodPost, path: "/api/v1/notifications/t1/test", want: http.StatusBadGateway},
	} {
		code, _ := h.do(t, test.method, test.path, test.body)
		assert.Equal(t, test.want, code, "%s %s %s", test.method, test.path, test.body)
	}
}

// TestTargetRoutesRefused covers callers who may not manage targets. It also
// covers a gpsu without a notifications block. That gpsu has no such routes.
func TestTargetRoutesRefused(t *testing.T) {
	t.Parallel()

	for _, role := range []auth.Role{auth.RoleOperator, auth.RoleViewer} {
		h, _ := notificationsHarness(t, role)

		code, _ := h.do(t, http.MethodGet, "/api/v1/notifications", "")
		assert.Equal(t, http.StatusForbidden, code, "%+v", role)
	}

	h, _ := notificationsHarness(t, auth.RoleAdmin)
	h.caller.Via = users.ViaToken

	code, _ := h.do(t, http.MethodPost, "/api/v1/notifications", `{}`)
	assert.Equal(t, http.StatusForbidden, code, "a personal API token may only read them")

	code, _ = newHarness(t, auth.RoleAdmin).do(t, http.MethodGet, "/api/v1/notifications", "")
	assert.Equal(t, http.StatusNotFound, code)
}

// TestPolicyRoutes covers where targets may send. An admin reads the policy
// and replaces it. A policy that does not read or that the manager refuses
// is a 400. The loopback permission never shows.
func TestPolicyRoutes(t *testing.T) {
	t.Parallel()

	h, targets := notificationsHarness(t, auth.RoleAdmin)
	saved := notify.Policy{Services: []string{"gotify"}, AllowPrivate: false, AllowLoopback: false}
	targets.EXPECT().Policy().Return(notify.Policy{Services: nil, AllowPrivate: true, AllowLoopback: true}).Once()
	targets.EXPECT().SavePolicy(mock.Anything, "admin", saved).Return(nil).Once()
	targets.EXPECT().Policy().Return(saved).Once()
	targets.EXPECT().SavePolicy(mock.Anything, "admin", mock.Anything).
		Return(fmt.Errorf("%w: \"nosuch\" is not a service", notify.ErrInvalid)).Once()
	targets.EXPECT().SavePolicy(mock.Anything, "admin", mock.Anything).Return(errBroken).Once()

	code, body := h.do(t, http.MethodGet, "/api/v1/notifications/policy", "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"allowPrivate":true}`, body)

	code, body = h.do(t, http.MethodPut, "/api/v1/notifications/policy",
		`{"services":["gotify"],"allowPrivate":false}`)
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"services":["gotify"],"allowPrivate":false}`, body)

	code, body = h.do(t, http.MethodPut, "/api/v1/notifications/policy", `{"services":["nosuch"]}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "is not a service")

	code, _ = h.do(t, http.MethodPut, "/api/v1/notifications/policy", `{"allowLoopback":true}`)
	assert.Equal(t, http.StatusBadRequest, code, "the loopback permission is no field")

	code, _ = h.do(t, http.MethodPut, "/api/v1/notifications/policy", `{"services":["gotify"]}`)
	assert.Equal(t, http.StatusInternalServerError, code)
}

// TestHistoryRoute covers the notification history. A full page names the
// time to page back from. A short page is the last. A time or size that
// does not parse is refused.
func TestHistoryRoute(t *testing.T) {
	t.Parallel()

	h, targets := notificationsHarness(t, auth.RoleAdmin)
	sent := notify.Record{
		Time: time.Unix(2000, 0).UTC(), ID: "n2", Server: "r730xd", Title: "handed off", Severity: notify.SeverityCritical,
		Deliveries: []notify.Delivery{{Target: "phone", Outcome: notify.OutcomeFailed, Reason: "401"}},
	}
	older := sent
	older.Time, older.ID = time.Unix(1000, 0).UTC(), "n1"

	targets.EXPECT().History(mock.Anything, time.Time{}, 2).Return([]notify.Record{sent, older}, nil).Once()
	targets.EXPECT().History(mock.Anything, time.Unix(1000, 0).UTC(), 20).Return(nil, nil).Once()
	targets.EXPECT().History(mock.Anything, time.Time{}, 20).Return(nil, errBroken).Once()

	code, body := h.do(t, http.MethodGet, "/api/v1/notifications/history?limit=2", "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"older":"1970-01-01T00:16:40Z","notifications":[
		{"time":"1970-01-01T00:33:20Z","id":"n2","server":"r730xd","severity":"critical","title":"handed off",
		 "deliveries":[{"target":"phone","outcome":"failed","reason":"401"}]},
		{"time":"1970-01-01T00:16:40Z","id":"n1","server":"r730xd","severity":"critical","title":"handed off",
		 "deliveries":[{"target":"phone","outcome":"failed","reason":"401"}]}]}`, body)

	code, body = h.do(t, http.MethodGet, "/api/v1/notifications/history?before=1970-01-01T00:16:40Z", "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"older":null,"notifications":[]}`, body)

	for _, query := range []string{"?before=yesterday", "?limit=0", "?limit=101"} {
		code, _ = h.do(t, http.MethodGet, "/api/v1/notifications/history"+query, "")
		assert.Equal(t, http.StatusBadRequest, code, query)
	}

	code, _ = h.do(t, http.MethodGet, "/api/v1/notifications/history", "")
	assert.Equal(t, http.StatusInternalServerError, code)
}
