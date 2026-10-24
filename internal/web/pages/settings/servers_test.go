// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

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
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// r730xd is a server that controls its fans.
var r730xd = inventory.Server{
	Settings: config.Server{Name: "r730xd", Host: "idrac.example", Username: "gpsu", Template: "r730xd-legacy"},
	Sealed:   true, Running: true,
}

// fleetOf is a fleet of three servers. One controls its fans. One observes
// them. One did not start.
var fleetOf = []inventory.Server{
	{Settings: config.Server{Name: "r630-lab", Host: "192.0.2.14", Template: "quiet", Observe: true}, Running: true},
	{Settings: config.Server{Name: "r640-nas", Host: "192.0.2.13", Template: "balanced"}, Problem: "no password"},
	r730xd,
}

// check is what a test of r730xd read.
var check = inventory.Check{
	Report: probe.Report{
		Power: &dcmi.PowerReading{Current: 175}, Device: ipmi.DeviceID{ManufacturerID: ipmi.ManufacturerDell},
		PCIeCooling: new(false),
		Sensors: []probe.Sensor{
			{
				Name: "Inlet Temp", Value: 21, Number: 4, Unit: sdr.UnitCelsius, Type: sdr.SensorTemperature,
				Valid: true,
			},
			{Name: "Temp", Value: 37, Number: 0x0E, Unit: sdr.UnitCelsius, Type: sdr.SensorTemperature, Valid: true},
			{Name: "Exhaust Temp", Number: 1, Unit: sdr.UnitCelsius, Type: sdr.SensorTemperature},
			{Name: "Fan1 RPM", Value: 3600, Number: 0x30, Unit: sdr.UnitRPM, Type: sdr.SensorFan, Valid: true},
		},
	},
	Roles: []control.Role{control.RoleInlet, control.RoleCPU, control.RoleExhaust, ""},
}

// TestShowServers covers the list. Each server shows its state. One that did
// not start says why. The key line names the seal key. ?remove= asks to
// confirm removing a server. ?done= confirms a change.
func TestShowServers(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.servers.EXPECT().List(mock.Anything).Return(fleetOf, nil)
	h.servers.EXPECT().SealKey().Return("7f3a9c21").Once()
	h.servers.EXPECT().SealKey().Return("").Once()

	reply := h.page.Get(t, "/settings/servers?done=added&remove=r730xd")
	assert.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"Server added. Fan control started.", "key 7f3a9c21", "3 servers · 2 running · 1 stopped", "Observes",
		"Stopped", "no password", "Controls", "Remove r730xd?", `action="/settings/servers/r730xd/remove"`,
		`action="/settings/servers/r730xd/test"`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.NotContains(t, reply.Body, `action="/settings/servers/r640-nas/test"`, "a stopped server cannot be tested")

	reply = h.page.Get(t, "/settings/servers")
	assert.Contains(t, reply.Body, "No seal key")
}

// TestShowServersFails covers a list that cannot be read and callers who
// may not manage servers.
func TestShowServersFails(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.servers.EXPECT().List(mock.Anything).Return(nil, errBroken)

	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/settings/servers").Status)

	operator := newFixture(t, auth.RoleOperator)
	assert.Equal(t, http.StatusForbidden, operator.page.Get(t, "/settings/servers").Status)
}

// TestTestServer covers testing a server. The page shows what its BMC read
// and the role of each sensor gpsu reads. A server that does not run, one
// that waits after a refused login, and one gpsu does not have each say so.
func TestTestServer(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.servers.EXPECT().List(mock.Anything).Return(fleetOf, nil)
	h.servers.EXPECT().SealKey().Return("7f3a9c21")
	h.servers.EXPECT().Test(mock.Anything, mock.Anything, "r730xd").Return(check, nil).Once()
	h.servers.EXPECT().Test(mock.Anything, mock.Anything, "r640-nas").
		Return(inventory.Check{}, fmt.Errorf("%w: no password", inventory.ErrNotRunning)).Once()
	h.servers.EXPECT().Test(mock.Anything, mock.Anything, "r730xd").
		Return(inventory.Check{}, fmt.Errorf("%w: r730xd: %w until 18:00", inventory.ErrTest, lanplus.ErrLoginBackoff)).Once()
	h.servers.EXPECT().Test(mock.Anything, mock.Anything, "r720").Return(inventory.Check{}, inventory.ErrUnknown).Once()
	h.servers.EXPECT().Test(mock.Anything, mock.Anything, "r740").Return(inventory.Check{}, errBroken).Once()

	reply := h.page.Post(t, "/settings/servers/r730xd/test", url.Values{})
	assert.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"Test · r730xd", "IPMI", "175 W", "PCIe cooling response: Disabled", "0x04", "Inlet", "21 °C", "0x0E", "CPU", "37 °C", "unavailable", "3600 RPM",
	} {
		assert.Contains(t, reply.Body, part)
	}

	reply = h.page.Post(t, "/settings/servers/r640-nas/test", url.Values{})
	assert.Equal(t, http.StatusBadGateway, reply.Status)
	assert.Contains(t, reply.Body, "The server is not running: no password.")

	reply = h.page.Post(t, "/settings/servers/r730xd/test", url.Values{})
	assert.Equal(t, http.StatusServiceUnavailable, reply.Status)
	assert.Contains(t, reply.Body, "refused gpsu&#39;s last login")

	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/settings/servers/r720/test", url.Values{}).Status)
	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/servers/r740/test", url.Values{}).Status)
}

// TestRemoveServer covers removing a server. The admin types its name. A
// wrong name asks again. A server whose fans were not handed back is removed
// and says so.
func TestRemoveServer(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.servers.EXPECT().List(mock.Anything).Return(fleetOf, nil)
	h.servers.EXPECT().SealKey().Return("7f3a9c21")
	h.servers.EXPECT().Delete(mock.Anything, inventory.Actor{Subject: "admin", Role: auth.RoleAdmin}, "r730xd").
		Return(nil).Once()
	h.servers.EXPECT().Delete(mock.Anything, mock.Anything, "r730xd").
		Return(fmt.Errorf("%w: the BMC did not answer", inventory.ErrNotHandedBack)).Once()
	h.servers.EXPECT().Delete(mock.Anything, mock.Anything, "r720").Return(inventory.ErrUnknown).Once()
	h.servers.EXPECT().Delete(mock.Anything, mock.Anything, "r740").Return(errBroken).Once()

	reply := h.page.Post(t, "/settings/servers/r730xd/remove", url.Values{"confirm": {"r720"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Type the server&#39;s name to remove it.")
	assert.Contains(t, reply.Body, "Remove r730xd?")

	reply = h.page.Post(t, "/settings/servers/r730xd/remove", url.Values{"confirm": {"r730xd"}})
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/servers?done=removed", reply.Header.Get("Location"))

	reply = h.page.Post(t, "/settings/servers/r730xd/remove", url.Values{"confirm": {"r730xd"}})
	assert.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "The iDRAC did not take its fans back.")

	assert.Equal(t, http.StatusNotFound,
		h.page.Post(t, "/settings/servers/r720/remove", url.Values{"confirm": {"r720"}}).Status)
	assert.Equal(t, http.StatusInternalServerError,
		h.page.Post(t, "/settings/servers/r740/remove", url.Values{"confirm": {"r740"}}).Status)
}
