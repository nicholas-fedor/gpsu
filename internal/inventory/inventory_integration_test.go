// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory_test

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// logger discards everything.
type logger struct{}

// Debug discards a message.
func (logger) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (logger) Info(context.Context, string, ...any) {}

// Warn discards a message.
func (logger) Warn(context.Context, string, ...any) {}

// recordingFleet keeps the servers it runs and what was asked of it.
type recordingFleet struct {
	// specs are the running servers by name.
	specs map[string]*fleet.Spec

	// controllers are the running servers' controllers by name. Each is made
	// on its first use and kept until its server changes or leaves.
	controllers map[string]*control.Controller

	// calls lists "add name", "replace name", and "remove name" in order.
	calls []string

	// mu guards specs, controllers, and calls.
	mu sync.Mutex
}

// bmc is a fake R730xd BMC as a running server's session.
type bmc struct {
	*fakebmc.Server
}

// admin is an admin who changes servers.
var admin = inventory.Actor{Subject: "sam", Role: auth.RoleAdmin}

// Add runs a server.
//
// Parameters:
//   - spec: the server.
//
// Returns:
//   - error: [fleet.ErrExists] for a server it runs.
func (f *recordingFleet) Add(spec *fleet.Spec) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, ok := f.specs[spec.Control.Name]; ok {
		return fleet.ErrExists
	}

	f.specs[spec.Control.Name] = spec
	f.calls = append(f.calls, "add "+spec.Control.Name)

	return nil
}

// Replace runs a server with new settings.
//
// Parameters:
//   - spec: the server.
//
// Returns:
//   - error: [fleet.ErrUnknown] for a server it does not run.
func (f *recordingFleet) Replace(spec *fleet.Spec) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, ok := f.specs[spec.Control.Name]; !ok {
		return fleet.ErrUnknown
	}

	f.specs[spec.Control.Name] = spec
	delete(f.controllers, spec.Control.Name)
	f.calls = append(f.calls, "replace "+spec.Control.Name)

	return nil
}

// Remove stops a server.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - error: [fleet.ErrUnknown] for a server it does not run.
func (f *recordingFleet) Remove(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, ok := f.specs[name]; !ok {
		return fleet.ErrUnknown
	}

	delete(f.specs, name)
	delete(f.controllers, name)
	f.calls = append(f.calls, "remove "+name)

	return nil
}

// Names returns the running servers' names in order.
//
// Returns:
//   - []string: the names.
func (f *recordingFleet) Names() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Sorted(maps.Keys(f.specs))
}

// Controller returns a running server's controller. Its first use makes it
// and ticks it once on a fake R730xd BMC.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - *control.Controller: the controller, or nil.
//   - bool: false for a server it does not run.
func (f *recordingFleet) Controller(name string) (*control.Controller, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if controller, ok := f.controllers[name]; ok {
		return controller, true
	}

	spec, ok := f.specs[name]
	if !ok {
		return nil, false
	}

	session := bmc{Server: fakebmc.New(fakebmc.Config{
		Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading(),
	})}

	controller, err := control.New(&spec.Control, session, logger{}, discard{})
	if err != nil {
		return nil, false
	}

	controller.Tick(context.Background())
	f.controllers[name] = controller

	return controller, true
}

// discard drops the samples a controller records.
type discard struct{}

// Record drops a sample.
func (discard) Record(string, *control.Sample) {}

// Session returns a fake R730xd BMC for a running server.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - control.Session: the session.
//   - bool: false for a server it does not run.
func (f *recordingFleet) Session(name string) (control.Session, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, ok := f.specs[name]; !ok {
		return nil, false
	}

	return bmc{Server: fakebmc.New(fakebmc.Config{
		Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading(),
	})}, true
}

// Close does nothing.
//
// Returns:
//   - error: always nil.
func (bmc) Close(context.Context) error { return nil }

// spec returns a running server.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - *fleet.Spec: the server, or nil.
func (f *recordingFleet) spec(name string) *fleet.Spec {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.specs[name]
}

// harness is an inventory over a SQLite store and a recording fleet.
type harness struct {
	// stock is the inventory.
	stock *inventory.Service

	// database keeps the servers.
	database *store.Store

	// fleet runs them.
	fleet *recordingFleet
}

// keyOf derives a seal key from repeated characters.
//
// Parameters:
//   - tb: the test or benchmark.
//   - character: the character repeated into the key.
//
// Returns:
//   - *seal.Key: the key.
func keyOf(tb testing.TB, character string) *seal.Key {
	tb.Helper()

	key, err := seal.NewKey(secret.Secret(strings.Repeat(character, 32)))
	require.NoError(tb, err)

	return key
}

// newHarness returns an inventory over a fresh SQLite database.
//
// Parameters:
//   - tb: the test or benchmark.
//   - keys: seal the passwords, or nil for none.
//
// Returns:
//   - *harness: the inventory.
func newHarness(tb testing.TB, keys *seal.Keyring) *harness {
	tb.Helper()

	database, err := store.Open(tb.Context(), store.DriverSQLite, filepath.Join(tb.TempDir(), "gpsu.db"))
	require.NoError(tb, err)
	tb.Cleanup(func() { assert.NoError(tb, database.Close()) })

	return reopen(database, keys)
}

// reopen returns an inventory over an existing database and a new fleet. It
// stands in for gpsu starting again.
//
// Parameters:
//   - database: the database.
//   - keys: seal the passwords, or nil for none.
//
// Returns:
//   - *harness: the inventory.
func reopen(database *store.Store, keys *seal.Keyring) *harness {
	running := &recordingFleet{
		specs: map[string]*fleet.Spec{}, controllers: map[string]*control.Controller{}, calls: nil, mu: sync.Mutex{},
	}

	return &harness{
		database: database, fleet: running,
		stock: inventory.New(inventory.Config{
			Store: database, Fleet: running, Keys: keys, Secrets: nil, Log: logger{}, Now: time.Now, Passive: false,
		}),
	}
}

// settings returns a server's settings that set only what has no default.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - config.Server: the settings.
func settings(name string) config.Server {
	return config.Server{
		Limits: config.LimitOverrides{}, Timeout: nil, Sensors: nil, Interval: nil, Hysteresis: nil,
		PasswordVault: nil, Name: name, Host: name + ".example", Username: "gpsu", Template: control.TemplateQuiet,
		Privilege: "", CipherSuites: nil, Passive: false,
	}
}

// password resolves a running server's password.
//
// Parameters:
//   - t: the test.
//   - spec: the server.
//
// Returns:
//   - secret.Secret: the password.
func password(t *testing.T, spec *fleet.Spec) secret.Secret {
	t.Helper()

	require.NotNil(t, spec)

	value, err := spec.Session.Password.Resolve(t.Context())
	require.NoError(t, err)

	return value
}

// add stores a server with a sealed password and starts it.
//
// Parameters:
//   - tb: the test or benchmark.
//   - h: the inventory.
//   - name: the server's name.
func add(tb testing.TB, h *harness, name string) {
	tb.Helper()

	_, err := h.stock.Create(tb.Context(), admin, &inventory.Change{Password: "calvin", Settings: settings(name)})
	require.NoError(tb, err)
}

// listed returns the names of the servers the inventory lists.
//
// Parameters:
//   - t: the test.
//   - h: the inventory.
//
// Returns:
//   - []string: the names in the list's order.
func listed(t *testing.T, h *harness) []string {
	t.Helper()

	servers, err := h.stock.List(t.Context())
	require.NoError(t, err)

	names := make([]string, 0, len(servers))
	for i := range servers {
		names = append(names, servers[i].Settings.Name)
	}

	return names
}

// TestInventoryLifecycle covers a server's life. Adding it seals its
// password and starts its controller. Changing it restarts the controller
// and keeps the password. Removing it stops the controller. Each change is
// audited without the password.
func TestInventoryLifecycle(t *testing.T) {
	t.Parallel()

	key := keyOf(t, "a")
	h := newHarness(t, seal.NewKeyring(key))
	assert.Equal(t, key.ID(), h.stock.SealKey())

	added, err := h.stock.Create(t.Context(), admin, &inventory.Change{Password: "calvin", Settings: settings("r730xd")})
	require.NoError(t, err)
	assert.True(t, added.Sealed)
	assert.Equal(t, "sam", added.CreatedBy)
	assert.Equal(t, secret.Secret("calvin"), password(t, h.fleet.spec("r730xd")))

	row, err := h.database.Server(t.Context(), "r730xd")
	require.NoError(t, err)
	assert.NotContains(t, string(row.SealedPassword), "calvin")
	assert.NotContains(t, row.Settings, "calvin")

	changed := settings("r730xd")
	changed.Hysteresis, changed.Passive = new(1.0), true

	updated, err := h.stock.Update(t.Context(), admin, "r730xd", &inventory.Change{Password: "", Settings: changed})
	require.NoError(t, err)
	assert.Equal(t, "r730xd", updated.Settings.Name)
	assert.True(t, h.fleet.spec("r730xd").Control.Passive)
	assert.InDelta(t, 1, h.fleet.spec("r730xd").Control.Policy.Hysteresis, 0)
	assert.Equal(t, secret.Secret("calvin"), password(t, h.fleet.spec("r730xd")), "the sealed password stays")

	before := h.fleet.spec("r730xd")
	changed.Privilege = "user"

	_, err = h.stock.Update(t.Context(), admin, "r730xd", &inventory.Change{Password: "hunter2", Settings: changed})
	require.NoError(t, err)
	assert.Equal(t, secret.Secret("hunter2"), password(t, h.fleet.spec("r730xd")))
	assert.Equal(t, secret.Secret("calvin"), password(t, before), "the earlier login never gets the new password")

	listed, err := h.stock.List(t.Context())
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "r730xd.example", listed[0].Settings.Host)

	require.NoError(t, h.stock.Delete(t.Context(), admin, "r730xd"))
	assert.Empty(t, h.fleet.Names())

	_, err = h.stock.Get(t.Context(), "r730xd")
	require.ErrorIs(t, err, inventory.ErrUnknown)

	assert.Equal(t, []string{"add r730xd", "replace r730xd", "replace r730xd", "remove r730xd"}, h.fleet.calls)

	events, err := h.database.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 4)

	details := make([]string, 0, len(events))
	for _, event := range slices.Backward(events) {
		assert.Equal(t, "sam", event.Actor)
		assert.Equal(t, "r730xd", event.Server)
		details = append(details, event.Action+": "+event.Detail)
	}

	assert.Equal(t, []string{
		"server-add: Added at r730xd.example on the quiet template",
		"server-change: Changed hysteresis, passive",
		"server-change: Changed password, privilege",
		"server-remove: Removed",
	}, details)
}

// TestInventoryRefuses covers each change the inventory refuses. Nothing is
// stored and no controller starts.
func TestInventoryRefuses(t *testing.T) {
	t.Parallel()

	h := newHarness(t, seal.NewKeyring(keyOf(t, "a")))
	add(t, h, "r730xd")

	viewer := inventory.Actor{Subject: "lee", Role: auth.RoleOperator}
	unknownTemplate := settings("r720")
	unknownTemplate.Template = "loud"
	inVault := settings("r720")
	inVault.PasswordVault = &config.VaultSecret{Mount: "", Path: "gpsu/r720", Key: "password"}

	tests := map[string]struct {
		change func() error
		want   error
	}{
		"operator adds": {
			change: func() error {
				_, err := h.stock.Create(t.Context(), viewer, &inventory.Change{Password: "p", Settings: settings("r720")})

				return err
			},
			want: inventory.ErrForbidden,
		},
		"operator changes": {
			change: func() error {
				_, err := h.stock.Update(t.Context(), viewer, "r730xd", &inventory.Change{Password: "", Settings: settings("")})

				return err
			},
			want: inventory.ErrForbidden,
		},
		"operator removes": {
			change: func() error { return h.stock.Delete(t.Context(), viewer, "r730xd") },
			want:   inventory.ErrForbidden,
		},
		"name taken": {
			change: func() error {
				_, err := h.stock.Create(t.Context(), admin, &inventory.Change{Password: "p", Settings: settings("r730xd")})

				return err
			},
			want: inventory.ErrExists,
		},
		"unknown template": {
			change: func() error {
				_, err := h.stock.Create(t.Context(), admin, &inventory.Change{Password: "p", Settings: unknownTemplate})

				return err
			},
			want: inventory.ErrInvalid,
		},
		"no password": {
			change: func() error {
				_, err := h.stock.Create(t.Context(), admin, &inventory.Change{Password: "", Settings: settings("r720")})

				return err
			},
			want: inventory.ErrPassword,
		},
		"password and Vault": {
			change: func() error {
				_, err := h.stock.Create(t.Context(), admin, &inventory.Change{Password: "p", Settings: inVault})

				return err
			},
			want: inventory.ErrPassword,
		},
		"Vault not set up": {
			change: func() error {
				_, err := h.stock.Create(t.Context(), admin, &inventory.Change{Password: "", Settings: inVault})

				return err
			},
			want: inventory.ErrPassword,
		},
		"renamed": {
			change: func() error {
				_, err := h.stock.Update(t.Context(), admin, "r730xd", &inventory.Change{Password: "", Settings: settings("r720")})

				return err
			},
			want: inventory.ErrInvalid,
		},
		"unknown server changed": {
			change: func() error {
				_, err := h.stock.Update(t.Context(), admin, "r720", &inventory.Change{Password: "", Settings: settings("")})

				return err
			},
			want: inventory.ErrUnknown,
		},
		"unknown server removed": {
			change: func() error { return h.stock.Delete(t.Context(), admin, "r720") },
			want:   inventory.ErrUnknown,
		},
	}

	t.Cleanup(func() {
		assert.Equal(t, []string{"r730xd"}, h.fleet.Names())

		listed, err := h.stock.List(context.WithoutCancel(t.Context()))
		require.NoError(t, err)
		assert.Len(t, listed, 1)
	})

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, test.change(), test.want)
		})
	}
}

// TestInventoryAllPassive covers gpsu run with --passive. Every server
// runs in passive mode. A server stored then must still hold without it. A
// session below administrator therefore needs passive mode in its own
// settings.
func TestInventoryAllPassive(t *testing.T) {
	t.Parallel()

	passive := newHarness(t, seal.NewKeyring(keyOf(t, "a")))
	passive.stock = inventory.New(inventory.Config{
		Store: passive.database, Fleet: passive.fleet, Keys: seal.NewKeyring(keyOf(t, "a")), Secrets: nil,
		Log: logger{}, Now: time.Now, Passive: true,
	})

	reader := settings("r730xd")
	reader.Privilege = "user"

	_, err := passive.stock.Create(t.Context(), admin, &inventory.Change{Password: "calvin", Settings: reader})
	require.ErrorIs(t, err, inventory.ErrInvalid)

	reader.Passive = true

	_, err = passive.stock.Create(t.Context(), admin, &inventory.Change{Password: "calvin", Settings: reader})
	require.NoError(t, err)

	added := settings("r720")
	_, err = passive.stock.Create(t.Context(), admin, &inventory.Change{Password: "calvin", Settings: added})
	require.NoError(t, err)
	assert.True(t, passive.fleet.spec("r720").Control.Passive, "--passive reaches every server")
}

// TestInventoryRefusalReasons covers what a refused change says. Each reason
// reads without the packages' error text. A setting's reason comes through
// from the settings it names.
func TestInventoryRefusalReasons(t *testing.T) {
	t.Parallel()

	h := newHarness(t, seal.NewKeyring(keyOf(t, "a")))
	add(t, h, "r730xd")

	noTemplate := settings("r740")
	noTemplate.Template = ""

	for name, test := range map[string]struct {
		change func() error
		want   string
	}{
		"taken name": {
			change: func() error {
				_, err := h.stock.Create(t.Context(), admin, &inventory.Change{Password: "p", Settings: settings("r730xd")})

				return err
			},
			want: "a server named r730xd exists. Choose another name",
		},
		"no password": {
			change: func() error {
				_, err := h.stock.Create(t.Context(), admin, &inventory.Change{Password: "", Settings: settings("r720")})

				return err
			},
			want: "enter a password or name its key in Vault",
		},
		"no template": {
			change: func() error {
				_, err := h.stock.Create(t.Context(), admin, &inventory.Change{Password: "p", Settings: noTemplate})

				return err
			},
			want: "choose a template",
		},
		"unknown": {
			change: func() error {
				_, err := h.stock.Get(t.Context(), "r999")

				return err
			},
			want: "no server is named r999",
		},
	} {
		reason, ok := refusal.Reason(test.change())
		require.True(t, ok, name)
		assert.Equal(t, test.want, reason, name)
	}
}

// TestInventoryWithoutKey covers gpsu without a seal key. A typed password
// has nowhere to go. No key names where passwords are sealed.
func TestInventoryWithoutKey(t *testing.T) {
	t.Parallel()

	h := newHarness(t, nil)
	assert.Empty(t, h.stock.SealKey())

	_, err := h.stock.Create(t.Context(), admin, &inventory.Change{Password: "calvin", Settings: settings("r730xd")})
	require.ErrorIs(t, err, inventory.ErrPassword)
}

// TestInventoryKeyGone covers gpsu started without the seal key its stored
// passwords need. The server doesn't start. The list says why and what to
// set. It shows no error text.
func TestInventoryKeyGone(t *testing.T) {
	t.Parallel()

	h := newHarness(t, seal.NewKeyring(keyOf(t, "a")))
	add(t, h, "r730xd")

	keyless := reopen(h.database, nil)
	require.NoError(t, keyless.stock.Load(t.Context()))
	assert.Empty(t, keyless.fleet.Names())

	servers, err := keyless.stock.List(t.Context())
	require.NoError(t, err)
	require.Len(t, servers, 1)
	assert.False(t, servers[0].Running)
	assert.Equal(t, "Its password is encrypted with the seal key, and gpsu has no seal key. "+
		"Set GPSU_SEAL_KEY_FILE or GPSU_SEAL_KEY_VAULT, then restart gpsu.", servers[0].Problem)
}

// TestInventoryLoad covers gpsu starting again. Every stored server starts.
// A password sealed under a previous key is sealed again under the current
// one and still opens.
func TestInventoryLoad(t *testing.T) {
	t.Parallel()

	old, current := keyOf(t, "a"), keyOf(t, "b")
	h := newHarness(t, seal.NewKeyring(old))

	add(t, h, "r720")
	add(t, h, "r730xd")

	again := reopen(h.database, seal.NewKeyring(current, old))
	require.NoError(t, again.stock.Load(t.Context()))
	assert.Equal(t, []string{"r720", "r730xd"}, again.fleet.Names())

	row, err := h.database.Server(t.Context(), "r730xd")
	require.NoError(t, err)
	assert.Equal(t, current.ID(), row.KeyID, "sealed again under the current key")

	onlyCurrent := reopen(h.database, seal.NewKeyring(current))
	require.NoError(t, onlyCurrent.stock.Load(t.Context()))
	assert.Equal(t, secret.Secret("calvin"), password(t, onlyCurrent.fleet.spec("r730xd")))
}

// TestInventoryUnknownSetting covers stored settings with a key gpsu doesn't
// know, such as one from an older backup. The server doesn't start, so its
// fans stay with the iDRAC. It still lists with why. The other servers start.
func TestInventoryUnknownSetting(t *testing.T) {
	t.Parallel()

	h := newHarness(t, seal.NewKeyring(keyOf(t, "a")))

	add(t, h, "r720")
	add(t, h, "r730xd")

	row, err := h.database.Server(t.Context(), "r730xd")
	require.NoError(t, err)

	row.Settings = strings.Replace(row.Settings, `"passive":false`, `"observe":true`, 1)
	require.NoError(t, h.database.UpdateServer(t.Context(), &row))

	again := reopen(h.database, seal.NewKeyring(keyOf(t, "a")))
	require.NoError(t, again.stock.Load(t.Context()))
	assert.Equal(t, []string{"r720"}, again.fleet.Names())

	servers, err := again.stock.List(t.Context())
	require.NoError(t, err)
	require.Len(t, servers, 2)
	assert.Equal(t, "r730xd", servers[1].Settings.Name)
	assert.False(t, servers[1].Running)
	assert.Equal(t, "Its stored settings don't read. Edit it to enter them again, or remove it.", servers[1].Problem)
	assert.True(t, servers[0].Running)

	found, err := again.stock.Get(t.Context(), "r730xd")
	require.NoError(t, err)
	assert.NotEmpty(t, found.Problem)
}

// TestInventorySync covers a restore that replaces the stored servers. The
// fleet then runs what the store holds. A server gone from the store stops.
// One whose stored settings changed restarts with them. A new one starts.
// One that did not change keeps running. Its fans stay with gpsu. The list
// shows the restored servers only once the inventory syncs.
func TestInventorySync(t *testing.T) {
	t.Parallel()

	h := newHarness(t, seal.NewKeyring(keyOf(t, "a")))

	add(t, h, "r720")
	add(t, h, "r730xd")
	add(t, h, "r740")

	r750, err := h.database.Server(t.Context(), "r720")
	require.NoError(t, err)

	r750.Name = "r750"
	require.NoError(t, h.database.DeleteServer(t.Context(), "r720"))
	require.NoError(t, h.database.CreateServer(t.Context(), &r750))

	r740, err := h.database.Server(t.Context(), "r740")
	require.NoError(t, err)

	r740.Settings, r740.Updated = strings.Replace(r740.Settings, `"passive":false`, `"passive":true`, 1),
		r740.Updated.Add(time.Minute)
	require.NoError(t, h.database.UpdateServer(t.Context(), &r740))

	assert.Equal(t, []string{"r720", "r730xd", "r740"}, listed(t, h), "the list keeps what the inventory read")

	h.fleet.calls = nil
	h.stock.Forget()

	assert.Equal(t, []string{"r730xd", "r740", "r750"}, listed(t, h))
	assert.Equal(t, []string{"r730xd", "r740", "r750"}, h.fleet.Names())
	assert.Equal(t, []string{"remove r720", "replace r740", "add r750"}, h.fleet.calls)
	assert.True(t, h.fleet.spec("r740").Control.Passive)

	h.fleet.calls = nil
	h.stock.Forget()

	assert.Empty(t, h.fleet.calls, "a restore that changes no server restarts none")
}

// TestInventoryListDuringChanges covers lists read while admins change
// servers. Each list holds whole servers in name order. Once the changes end,
// the list holds what the store holds.
func TestInventoryListDuringChanges(t *testing.T) {
	t.Parallel()

	h := newHarness(t, seal.NewKeyring(keyOf(t, "a")))
	add(t, h, "r000")

	var readers sync.WaitGroup

	done := make(chan struct{})

	for range 4 {
		readers.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}

				servers, err := h.stock.List(t.Context())
				if err != nil || len(servers) == 0 {
					t.Errorf("list: %d servers, %v", len(servers), err)

					return
				}

				assert.Equal(t, "r000", servers[0].Settings.Name)
				assert.True(t, slices.IsSortedFunc(servers, func(a, b inventory.Server) int {
					return strings.Compare(a.Settings.Name, b.Settings.Name)
				}))
			}
		})
	}

	for i := 1; i <= 20; i++ {
		name := fmt.Sprintf("r%03d", i)
		add(t, h, name)

		changed := settings(name)
		changed.Passive = true

		_, err := h.stock.Update(t.Context(), admin, name, &inventory.Change{Password: "", Settings: changed})
		require.NoError(t, err)

		if i%2 == 0 {
			require.NoError(t, h.stock.Delete(t.Context(), admin, name))
		}
	}

	close(done)
	readers.Wait()

	stored, err := h.database.Servers(t.Context())
	require.NoError(t, err)

	servers, err := h.stock.List(t.Context())
	require.NoError(t, err)
	require.Len(t, servers, len(stored))

	for i := range stored {
		assert.Equal(t, stored[i].Name, servers[i].Settings.Name)
		assert.Equal(t, stored[i].Name != "r000", servers[i].Settings.Passive)
		assert.True(t, servers[i].Running)
	}
}

// TestInventoryTest covers testing a running server. It reads the BMC over
// the server's own session. It marks the sensors gpsu reads. A server that
// did not start shows why. Testing it says why too.
func TestInventoryTest(t *testing.T) {
	t.Parallel()

	h := newHarness(t, seal.NewKeyring(keyOf(t, "a")))
	add(t, h, "r730xd")

	check, err := h.stock.Test(t.Context(), admin, "r730xd")
	require.NoError(t, err)
	assert.Equal(t, "r730xd.example", check.Report.Address)
	require.Len(t, check.Roles, len(check.Report.Sensors))

	roles := map[string]control.Role{}
	for i, sensor := range check.Report.Sensors {
		if check.Roles[i] != "" {
			roles[sensor.Name+" "+strconv.Itoa(int(sensor.Instance))] = check.Roles[i]
		}
	}

	assert.Equal(t, map[string]control.Role{
		"Exhaust Temp 1": control.RoleExhaust, "Inlet Temp 1": control.RoleInlet, "Temp 1": control.RoleCPU,
		"Temp 2": control.RoleCPU,
	}, roles)

	require.NoError(t, h.database.CreateServer(t.Context(), &store.Server{
		Created: time.Now(), Updated: time.Now(), Name: "r720", Settings: `{"host": "h", "username": "u", "template": "loud"}`,
		KeyID: "", CreatedBy: "sam", UpdatedBy: "sam", SealedPassword: []byte("x"),
	}))
	h.stock.Forget()

	listed, err := h.stock.List(t.Context())
	require.NoError(t, err)
	require.Len(t, listed, 2)
	assert.False(t, listed[0].Running)
	assert.Equal(t, "Its template doesn't exist. Edit it to choose another.", listed[0].Problem)
	assert.True(t, listed[1].Running)
	assert.Empty(t, listed[1].Problem)
	assert.Nil(t, listed[0].PCIeCooling, "a server that does not run has no PCIe cooling response")
	assert.Equal(t, new(true), listed[1].PCIeCooling, "its controller read the iDRAC's")

	_, err = h.stock.Test(t.Context(), admin, "r720")
	require.ErrorIs(t, err, inventory.ErrNotRunning)
	assert.Contains(t, err.Error(), "Its template doesn't exist.")

	_, err = h.stock.Test(t.Context(), admin, "r740")
	require.ErrorIs(t, err, inventory.ErrUnknown)

	_, err = h.stock.Test(t.Context(), inventory.Actor{Subject: "lee", Role: auth.RoleOperator}, "r730xd")
	require.ErrorIs(t, err, inventory.ErrForbidden)
}
