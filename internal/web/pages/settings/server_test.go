// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// addForm is a form that adds r740 with every field set.
var addForm = url.Values{
	"name": {"r740"}, "host": {"192.0.2.15"}, "username": {"gpsu"}, "password": {"calvin"}, "privilege": {"user"},
	"cipherSuites": {"3"}, "timeout": {"5s"}, "template": {"balanced"}, "hysteresis": {"2"}, "interval": {"10s"},
	"mode": {"passive"}, "minPercent": {"15 %"}, "handoffHold": {"5m"}, "sensors": {"keep"},
	"pcieCooling": {"disabled"}, "anticipation": {"alternate"}, "anticipationRamp": {"6"}, "anticipationLead": {""},
	"inletHold": {"off"}, "inletHoldTime": {"10m"},
}

// TestAddServer covers the page that adds a server and the form it sends.
// Every field reaches the inventory. An empty field keeps its default.
func TestAddServer(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.servers.EXPECT().SealKey().Return("7f3a9c21")

	reply := h.page.Get(t, "/settings/servers?new")
	assert.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"Servers</a> › Add server", "key 7f3a9c21", `name="name"`, `action="/settings/servers"`, "Choose a template",
		"Default: 17,3", "Default: 5s", "Default: 4 points. Up to 10.", "Default: 1m", "Default: 30m",
		`name="anticipation" value="off" checked`, `name="inletHold" value="off" checked`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	var sent inventory.Change

	h.servers.EXPECT().Create(mock.Anything, inventory.Actor{Subject: "admin", Role: auth.RoleAdmin}, mock.Anything).
		RunAndReturn(func(_ context.Context, _ inventory.Actor, change *inventory.Change) (inventory.Server, error) {
			sent = *change

			return inventory.Server{}, nil
		}).Once()

	reply = h.page.Post(t, "/settings/servers", addForm)
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/servers?done=added", reply.Header.Get("Location"))

	assert.Equal(t, inventory.Change{
		Password: "calvin",
		Settings: config.Server{
			Name: "r740", Host: "192.0.2.15", Username: "gpsu", Privilege: "user", CipherSuites: []uint8{3},
			Timeout: new(5 * time.Second), Template: "balanced", Hysteresis: new(2.0), Interval: new(10 * time.Second),
			Passive: true, Limits: config.LimitOverrides{MinPercent: new(15.0), HandoffHold: new(5 * time.Minute)},
			PCIeCooling:  "disabled",
			Anticipation: config.AnticipationSettings{Trial: "alternate", Ramp: new(6.0), Lead: nil},
			InletHold:    config.InletHoldSettings{Trial: "off", Hold: new(10 * time.Minute)},
		},
	}, sent)
}

// TestAddServerRefused covers a form that does not read and a server the
// inventory refuses. Each draws the form again with what the admin typed.
// Any other failure is an error.
func TestAddServerRefused(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.servers.EXPECT().SealKey().Return("")
	h.servers.EXPECT().Create(mock.Anything, mock.Anything, mock.Anything).
		Return(inventory.Server{}, fmt.Errorf("%w: %w", inventory.ErrInvalid, refusal.Newf(config.ErrInvalidSetting, "template: missing"))).Once()
	h.servers.EXPECT().Create(mock.Anything, mock.Anything, mock.Anything).Return(inventory.Server{}, errBroken).Once()

	bad := url.Values{
		"name": {"r740"}, "host": {"h"}, "interval": {"soon"}, "minPercent": {"low"}, "maxPercent": {"NaN"}, "cipherSuites": {"1"},
		"passwordVault": {"nowhere"}, "timeout": {"later"}, "sensors": {"picked"},
	}

	reply := h.page.Post(t, "/settings/servers", bad)
	assert.Equal(t, http.StatusBadRequest, reply.Status)

	for _, part := range []string{
		"Reading interval &#34;soon&#34; is not a duration", "Minimum fan speed &#34;low&#34; is not a number",
		"Maximum fan speed &#34;NaN&#34; is not a number",
		"The cipher suite must be 3 or 17, not &#34;1&#34;.",
		"The password in Vault must look like kv:gpsu/r730xd#password, not &#34;nowhere&#34;.",
		"Pick at least one CPU sensor.", "Timeout &#34;later&#34;", `value="r740"`, `value="soon"`, "No seal key is configured.",
	} {
		assert.Contains(t, reply.Body, part)
	}

	reply = h.page.Post(t, "/settings/servers", url.Values{"name": {"r740"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Template: missing.")

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/servers", url.Values{}).Status)
}

// TestShowServer covers the page that changes a server. It shows each
// setting, the trials included. A setting at its default shows the default
// as its placeholder. The password never shows.
func TestShowServer(t *testing.T) {
	t.Parallel()

	number := uint8(14)
	own := r730xd
	own.Settings.Privilege, own.Settings.Hysteresis = "User", new(1.0)
	own.Settings.Interval, own.Settings.CipherSuites = new(90*time.Second), []uint8{17, 3}
	own.Settings.PasswordVault = &config.VaultSecret{Mount: "kv", Path: "gpsu/r730xd", Key: "password"}
	own.Settings.Limits.MinPercent = new(15.0)
	own.Settings.PCIeCooling, own.PCIeCooling = "enabled", new(false)
	own.Settings.Sensors = &control.Sensors{CPUs: []control.Selector{{Number: &number}}}
	own.Settings.Anticipation = config.AnticipationSettings{Trial: "record", Ramp: new(5.0), Lead: new(2 * time.Minute)}
	own.Settings.InletHold = config.InletHoldSettings{Trial: "on", Hold: nil}

	h := newFixture(t, auth.RoleAdmin)
	h.servers.EXPECT().Get(mock.Anything, "r730xd").Return(own, nil)
	h.servers.EXPECT().Get(mock.Anything, "r720").Return(inventory.Server{}, inventory.ErrUnknown)
	h.servers.EXPECT().Get(mock.Anything, "r740").Return(inventory.Server{}, errBroken)

	reply := h.page.Get(t, "/settings/servers/r730xd")
	assert.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"Servers</a> › r730xd", `value="idrac.example"`, `value="kv:gpsu/r730xd#password"`, `value="1m30s"`,
		`value="17,3"`, `value="15"`, `value="1"`, `value="user" checked`, "A password is saved. Enter a new one to replace it.",
		"CPUs: number=14. Inlet: none. Exhaust: none.", "Remove server", `formaction="/settings/servers/r730xd/sensors"`,
		`name="pcieCooling" value="enabled" checked`, "Third-party PCIe cooling response", "Current: Disabled",
		`name="anticipation" value="record" checked`, `name="anticipationRamp" value="5"`,
		`name="anticipationLead" value="2m"`, `name="inletHold" value="on" checked`, `name="inletHoldTime" value=""`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.NotContains(t, reply.Body, `name="inletHold" value="alternate"`, "the inlet hold can't alternate")
	assert.Equal(t, http.StatusNotFound, h.page.Get(t, "/settings/servers/r720").Status)
	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/settings/servers/r740").Status)
}

// TestSaveServer covers saving a server. Sensors the form keeps stay as they
// were. Picked roles name each sensor by number. Picking no CPU is refused.
// The defaults drop the server's own selectors.
func TestSaveServer(t *testing.T) {
	t.Parallel()

	stored := r730xd
	stored.Settings.Sensors = &control.Sensors{CPUs: []control.Selector{{Name: "Temp"}}}

	h := newFixture(t, auth.RoleAdmin)
	h.servers.EXPECT().Get(mock.Anything, "r730xd").Return(stored, nil)
	h.servers.EXPECT().Get(mock.Anything, "r720").Return(inventory.Server{}, inventory.ErrUnknown)

	var sent []*control.Sensors

	h.servers.EXPECT().Update(mock.Anything, mock.Anything, "r730xd", mock.Anything).
		RunAndReturn(func(_ context.Context, _ inventory.Actor, _ string, change *inventory.Change) (inventory.Server, error) {
			sent = append(sent, change.Settings.Sensors)

			return inventory.Server{}, nil
		}).Times(3)

	form := url.Values{"host": {"idrac.example"}, "username": {"gpsu"}, "template": {"quiet"}, "sensors": {"keep"}}

	reply := h.page.Post(t, "/settings/servers/r730xd", form)
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/servers?done=changed", reply.Header.Get("Location"))

	form.Set("sensors", "picked")
	form["sensor"] = []string{"0x04|Inlet Temp|21 °C", "0x0E|Temp|37 °C", "0x0F|Temp|35 °C", "bad"}
	form.Set("role-0x04", "inlet")
	form.Set("role-0x0E", "cpu")
	form.Set("role-0x0F", "")

	assert.Equal(t, http.StatusSeeOther, h.page.Post(t, "/settings/servers/r730xd", form).Status)

	form.Set("role-0x0E", "exhaust")

	reply = h.page.Post(t, "/settings/servers/r730xd", form)
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Pick at least one CPU sensor.")
	assert.Contains(t, reply.Body, `name="role-0x0F"`, "the picked roles stay")

	form.Set("sensors", "default")

	assert.Equal(t, http.StatusSeeOther, h.page.Post(t, "/settings/servers/r730xd", form).Status)
	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/settings/servers/r720", form).Status)

	inlet, cpu := uint8(4), uint8(0x0E)

	require.Len(t, sent, 3)
	assert.Equal(t, stored.Settings.Sensors, sent[0])
	assert.Equal(t, &control.Sensors{
		CPUs: []control.Selector{{Number: &cpu}}, Inlet: control.Selector{Number: &inlet}, Exhaust: control.Selector{},
	}, sent[1])
	assert.Nil(t, sent[2])
}

// TestSaveServerNotHandedBack covers a change that stands although the iDRAC
// didn't take its fans back. The list of servers says so.
func TestSaveServerNotHandedBack(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.servers.EXPECT().Get(mock.Anything, "r730xd").Return(r730xd, nil)
	h.servers.EXPECT().List(mock.Anything).Return(fleetOf, nil)
	h.servers.EXPECT().Update(mock.Anything, mock.Anything, "r730xd", mock.Anything).
		Return(inventory.Server{}, refusal.Wrap(inventory.ErrNotHandedBack, "the settings were saved", errBroken))

	reply := h.page.Post(t, "/settings/servers/r730xd", url.Values{"sensors": {"keep"}})
	assert.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "The settings were saved.")
	assert.Contains(t, reply.Body, "r640-nas", "the page lists the servers")
}

// TestSaveServerRefused covers a change the inventory refuses and any other
// failure.
func TestSaveServerRefused(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.servers.EXPECT().Get(mock.Anything, "r730xd").Return(r730xd, nil)
	h.servers.EXPECT().Get(mock.Anything, "r740").Return(inventory.Server{}, errBroken)
	h.servers.EXPECT().Update(mock.Anything, mock.Anything, "r730xd", mock.Anything).
		Return(inventory.Server{}, refusal.Newf(inventory.ErrPassword, "enter a password or name its key in Vault")).Once()
	h.servers.EXPECT().Update(mock.Anything, mock.Anything, "r730xd", mock.Anything).
		Return(inventory.Server{}, errBroken).Once()

	reply := h.page.Post(t, "/settings/servers/r730xd", url.Values{"sensors": {"keep"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Enter a password or name its key in Vault.")

	assert.Equal(t, http.StatusInternalServerError,
		h.page.Post(t, "/settings/servers/r730xd", url.Values{"sensors": {"keep"}}).Status)
	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/servers/r740", url.Values{}).Status)
}

// TestReadSensors covers reading a server's sensors without saving. The
// page lists each temperature sensor with the role it has now. Choosing the
// defaults says the next save uses them. A failed read says why.
func TestReadSensors(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.servers.EXPECT().Get(mock.Anything, "r730xd").Return(r730xd, nil)
	h.servers.EXPECT().Get(mock.Anything, "r720").Return(inventory.Server{}, inventory.ErrUnknown)
	h.servers.EXPECT().Get(mock.Anything, "r740").Return(inventory.Server{}, errBroken)
	h.servers.EXPECT().Test(mock.Anything, mock.Anything, "r730xd").Return(check, nil).Once()
	h.servers.EXPECT().Test(mock.Anything, mock.Anything, "r730xd").
		Return(inventory.Check{}, refusal.Wrap(inventory.ErrTest, "the test couldn't read the iDRAC. gpsu's log has the cause.", errBroken)).Once()
	h.servers.EXPECT().Test(mock.Anything, mock.Anything, "r730xd").Return(inventory.Check{}, errBroken).Once()

	reply := h.page.Post(t, "/settings/servers/r730xd/sensors", url.Values{"use": {"read"}, "host": {"typed.example"}})
	assert.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		`name="role-0x04"`, `<option value="inlet" selected>`, `name="role-0x0E"`, `<option value="cpu" selected>`,
		`name="sensors" value="picked"`, `value="0x04|Inlet Temp|21 °C"`, `value="typed.example"`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.NotContains(t, reply.Body, "Fan1 RPM", "only temperatures get a role")

	reply = h.page.Post(t, "/settings/servers/r730xd/sensors", url.Values{"use": {"defaults"}})
	assert.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, `name="sensors" value="default"`)
	assert.Contains(t, reply.Body, "Save to use them.")

	reply = h.page.Post(t, "/settings/servers/r730xd/sensors", url.Values{"use": {"read"}})
	assert.Equal(t, http.StatusBadGateway, reply.Status)
	assert.Contains(t, reply.Body, "The test couldn&#39;t read the iDRAC. gpsu&#39;s log has the cause.")
	assert.NotContains(t, reply.Body, errBroken.Error(), "the page leaves the BMC's failure to the log")

	assert.Equal(t, http.StatusInternalServerError,
		h.page.Post(t, "/settings/servers/r730xd/sensors", url.Values{"use": {"read"}}).Status)
	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/settings/servers/r720/sensors", url.Values{}).Status)
	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/servers/r740/sensors", url.Values{}).Status)
}
