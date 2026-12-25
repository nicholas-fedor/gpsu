// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
	"github.com/nicholas-fedor/gpsu/internal/probe"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/rest/mocks"
)

// stored is a server as the inventory returns it.
var stored = inventory.Server{
	Created: time.Unix(1000, 0).UTC(), Updated: time.Unix(2000, 0).UTC(), CreatedBy: "admin", UpdatedBy: "admin",
	Settings: config.Server{Name: "r730xd", Host: "idrac.example", Username: "gpsu", Template: "quiet"},
	Problem:  "", Sealed: true, Running: true,
}

// inventoryHarness returns the API with an inventory for a caller of a role.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *harness: the harness.
//   - *mocks.MockInventory: the inventory.
func inventoryHarness(t *testing.T, role auth.Role) (*harness, *mocks.MockInventory) {
	t.Helper()

	h := newHarness(t, role)
	servers := mocks.NewMockInventory(t)
	h.app = fiber.New()

	v1 := h.app.Group(Prefix, func(c fiber.Ctx) error {
		authz.SetCaller(c, &h.caller)

		return c.Next()
	})

	New(&Deps{
		Access: h.access, Charts: h.charts, Dashboards: h.boards, History: h.history, Overrides: h.overrides,
		Defaults: h.defaults, Curves: h.curves, Users: h.users, Log: h.log, Live: h.hub, Notifications: nil,
		Inventory: servers, Profiling: false,
	}).Register(v1)

	return h, servers
}

// TestInventoryRoutes covers managing servers. An admin lists them, adds one,
// reads it, changes it, tests it, and removes it. A personal API token may do
// so too. No answer holds the password.
func TestInventoryRoutes(t *testing.T) {
	t.Parallel()

	h, servers := inventoryHarness(t, auth.RoleAdmin)
	h.caller.Via = users.ViaToken
	admin := inventory.Actor{Subject: "admin", Role: auth.RoleAdmin}
	settings := config.Server{Name: "r730xd", Host: "idrac.example", Username: "gpsu", Template: "quiet"}

	servers.EXPECT().List(mock.Anything).Return([]inventory.Server{stored}, nil).Once()
	servers.EXPECT().Create(mock.Anything, admin, &inventory.Change{Password: "calvin", Settings: settings}).
		Return(stored, nil).Once()
	servers.EXPECT().Get(mock.Anything, "r730xd").Return(stored, nil).Once()
	servers.EXPECT().Update(mock.Anything, admin, "r730xd", &inventory.Change{Password: "", Settings: settings}).
		Return(stored, nil).Once()
	servers.EXPECT().Test(mock.Anything, admin, "r730xd").Return(inventory.Check{
		Report: probe.Report{
			Power: &dcmi.PowerReading{Current: 112}, Address: "idrac.example",
			Device: ipmi.DeviceID{ManufacturerID: ipmi.ManufacturerDell, ProductID: 256},
			Sensors: []probe.Sensor{
				{Name: "Inlet Temp", Value: 22, Number: 4, Entity: sdr.EntitySystemBoard, Instance: 1, Unit: sdr.UnitCelsius, Valid: true},
				{Name: "Fan1 RPM", Value: 3600, Number: 48, Entity: sdr.EntityFan, Instance: 1, Unit: sdr.UnitRPM, Valid: true},
			},
		},
		Roles: []control.Role{control.RoleInlet, ""},
	}, nil).Once()
	servers.EXPECT().Delete(mock.Anything, admin, "r730xd").Return(nil).Once()

	code, body := h.do(t, http.MethodGet, "/api/v1/settings/servers", "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `[{"created":"1970-01-01T00:16:40Z","updated":"1970-01-01T00:33:20Z","createdBy":"admin",
		"updatedBy":"admin","sealed":true,"running":true,"pcieCooling":null,"settings":{"name":"r730xd","host":"idrac.example",
		"username":"gpsu","template":"quiet","limits":{},"passive":false}}]`, body)

	code, body = h.do(t, http.MethodPost, "/api/v1/settings/servers", `{"password":"calvin","settings":
		{"name":"r730xd","host":"idrac.example","username":"gpsu","template":"quiet"}}`)
	assert.Equal(t, http.StatusCreated, code)
	assert.NotContains(t, body, "calvin")

	code, _ = h.do(t, http.MethodGet, "/api/v1/settings/servers/r730xd", "")
	assert.Equal(t, http.StatusOK, code)

	code, _ = h.do(t, http.MethodPut, "/api/v1/settings/servers/r730xd",
		`{"settings":{"name":"r730xd","host":"idrac.example","username":"gpsu","template":"quiet"}}`)
	assert.Equal(t, http.StatusOK, code)

	code, body = h.do(t, http.MethodPost, "/api/v1/settings/servers/r730xd/test", "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"powerWatts":112,"pcieCooling":null,"address":"idrac.example","firmware":"0.00","ipmiVersion":"0.0",
		"manufacturerId":674,"productId":256,"sensors":[
		{"name":"Inlet Temp","role":"inlet","unit":"degrees C","value":22,"number":4,"entity":7,"instance":1,"valid":true},
		{"name":"Fan1 RPM","unit":"RPM","value":3600,"number":48,"entity":29,"instance":1,"valid":true}]}`, body)

	code, _ = h.do(t, http.MethodDelete, "/api/v1/settings/servers/r730xd", "")
	assert.Equal(t, http.StatusNoContent, code)
}

// TestInventoryRoutesFail covers each failure's answer.
func TestInventoryRoutesFail(t *testing.T) {
	t.Parallel()

	h, servers := inventoryHarness(t, auth.RoleAdmin)
	servers.EXPECT().List(mock.Anything).Return(nil, errBroken).Once()
	servers.EXPECT().Create(mock.Anything, mock.Anything, mock.Anything).
		Return(inventory.Server{}, fmt.Errorf("%w: r730xd", inventory.ErrExists)).Once()
	servers.EXPECT().Create(mock.Anything, mock.Anything, mock.Anything).
		Return(inventory.Server{}, fmt.Errorf("%w: %w", inventory.ErrInvalid,
			refusal.Newf(config.ErrInvalidSetting, "template: missing"))).Once()
	servers.EXPECT().Get(mock.Anything, "gone").Return(inventory.Server{}, inventory.ErrUnknown).Once()
	servers.EXPECT().Update(mock.Anything, mock.Anything, "r730xd", mock.Anything).
		Return(inventory.Server{}, inventory.ErrPassword).Once()
	servers.EXPECT().Update(mock.Anything, mock.Anything, "r730xd", mock.Anything).
		Return(inventory.Server{}, fmt.Errorf("%w: %w", inventory.ErrNotHandedBack, lanplus.ErrLoginBackoff)).Once()
	servers.EXPECT().Delete(mock.Anything, mock.Anything, "r730xd").Return(inventory.ErrNotHandedBack).Once()
	servers.EXPECT().Test(mock.Anything, mock.Anything, "r720").Return(inventory.Check{}, inventory.ErrNotRunning).Once()
	servers.EXPECT().Test(mock.Anything, mock.Anything, "r730xd").
		Return(inventory.Check{}, fmt.Errorf("%w: %w", inventory.ErrTest, lanplus.ErrLoginBackoff)).Once()
	servers.EXPECT().Test(mock.Anything, mock.Anything, "r730xd").Return(inventory.Check{}, inventory.ErrTest).Once()
	servers.EXPECT().Test(mock.Anything, mock.Anything, "r740").Return(inventory.Check{}, inventory.ErrForbidden).Once()

	valid := `{"settings":{"name":"r730xd"}}`

	for _, test := range []struct {
		method, path, body string
		want               int
	}{
		{method: http.MethodGet, path: "/api/v1/settings/servers", want: http.StatusInternalServerError},
		{method: http.MethodPost, path: "/api/v1/settings/servers", body: `{"bogus":1}`, want: http.StatusBadRequest},
		{method: http.MethodPost, path: "/api/v1/settings/servers", body: valid, want: http.StatusConflict},
		{method: http.MethodPost, path: "/api/v1/settings/servers", body: valid, want: http.StatusBadRequest},
		{method: http.MethodGet, path: "/api/v1/settings/servers/gone", want: http.StatusNotFound},
		{method: http.MethodPut, path: "/api/v1/settings/servers/r730xd", body: `[]`, want: http.StatusBadRequest},
		{method: http.MethodPut, path: "/api/v1/settings/servers/r730xd", body: valid, want: http.StatusBadRequest},
		{method: http.MethodPut, path: "/api/v1/settings/servers/r730xd", body: valid, want: http.StatusBadGateway},
		{method: http.MethodDelete, path: "/api/v1/settings/servers/r730xd", want: http.StatusBadGateway},
		{method: http.MethodPost, path: "/api/v1/settings/servers/r720/test", want: http.StatusConflict},
		{method: http.MethodPost, path: "/api/v1/settings/servers/r730xd/test", want: http.StatusServiceUnavailable},
		{method: http.MethodPost, path: "/api/v1/settings/servers/r730xd/test", want: http.StatusBadGateway},
		{method: http.MethodPost, path: "/api/v1/settings/servers/r740/test", want: http.StatusForbidden},
	} {
		code, _ := h.do(t, test.method, test.path, test.body)
		assert.Equal(t, test.want, code, "%s %s %s", test.method, test.path, test.body)
	}
}

// TestInventoryRefusalMessage covers a refused change's answer. It says the
// refusal's reason without the packages' error text around it.
func TestInventoryRefusalMessage(t *testing.T) {
	t.Parallel()

	h, servers := inventoryHarness(t, auth.RoleAdmin)
	servers.EXPECT().Create(mock.Anything, mock.Anything, mock.Anything).
		Return(inventory.Server{}, fmt.Errorf("%w: %w", inventory.ErrInvalid,
			refusal.Newf(config.ErrInvalidSetting, "template: missing"))).Once()

	code, body := h.do(t, http.MethodPost, "/api/v1/settings/servers", `{"settings":{"name":"r730xd"}}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Equal(t, "template: missing", body)
}

// TestInventoryRoutesRefused covers callers who may not manage servers. It
// also covers an API without an inventory. That API has no such routes.
func TestInventoryRoutesRefused(t *testing.T) {
	t.Parallel()

	for _, role := range []auth.Role{auth.RoleOperator, auth.RoleViewer} {
		h, _ := inventoryHarness(t, role)

		code, _ := h.do(t, http.MethodGet, "/api/v1/settings/servers", "")
		assert.Equal(t, http.StatusForbidden, code, "%+v", role)
	}

	code, _ := newHarness(t, auth.RoleAdmin).do(t, http.MethodGet, "/api/v1/settings/servers", "")
	assert.Equal(t, http.StatusNotFound, code)
}
