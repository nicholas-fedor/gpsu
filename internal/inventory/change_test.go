// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/inventory/mocks"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// TestCreateStartFails covers a server the fleet refuses. It is not kept.
func TestCreateStartFails(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.fleet.EXPECT().Add(mock.Anything).Return(errBroken)

	_, err := f.service.Create(t.Context(), admin, &Change{Password: "calvin", Settings: settings("r730xd")})
	require.ErrorIs(t, err, errBroken)

	_, err = f.database.Server(t.Context(), "r730xd")
	require.ErrorIs(t, err, store.ErrNotFound)
}

// TestUpdateRestartFails covers new settings the fleet refuses. The stored
// server keeps its old settings.
func TestUpdateRestartFails(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	add(t, f, "r730xd")

	f.fleet.EXPECT().Names().Return([]string{"r730xd"})
	f.fleet.EXPECT().Replace(mock.Anything).Return(errBroken)

	changed := settings("r730xd")
	changed.Passive = true

	_, err := f.service.Update(t.Context(), admin, "r730xd", &Change{Password: "", Settings: changed})
	require.ErrorIs(t, err, errBroken)

	kept, err := f.service.Get(t.Context(), "r730xd")
	require.NoError(t, err)
	assert.False(t, kept.Settings.Passive)
}

// TestUpdateNotHandedBack covers an old controller that couldn't hand its fans
// back when the new one replaced it. The new one runs, so the change stands. The
// server runs from its new settings and has no problem. A later sync leaves it
// alone. The change moved the server to another iDRAC. The message and the audit
// log name the one that didn't take its fans back. The message also says why. The
// log keeps the failure.
func TestUpdateNotHandedBack(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	add(t, f, "r730xd")

	f.fleet.EXPECT().Names().Return([]string{"r730xd"})
	f.fleet.EXPECT().Replace(mock.Anything).Return(&fleet.HandoffError{
		Err: lanplus.ErrTimeout, Server: "r730xd", Address: "r730xd.example", Users: nil,
	}).Once()

	changed := settings("r730xd")
	changed.Host = "new.example"
	changed.Passive = true

	_, err := f.service.Update(t.Context(), admin, "r730xd", &Change{Password: "", Settings: changed})
	require.ErrorIs(t, err, ErrNotHandedBack)
	require.ErrorIs(t, err, lanplus.ErrTimeout)
	assert.Equal(t, "The settings were saved, but the iDRAC at r730xd.example didn't take its fans back. The iDRAC "+
		"isn't answering. Check its network connection. gpsu keeps trying until the iDRAC takes the fans or gpsu "+
		"stops. You can also run gpsu handoff against it. Use its new address if it has one.", refusal.Sentence(err))

	logged := []string{"A server restarted without handing its fans back first"}
	assert.Equal(t, logged, f.log.logged())
	assert.Equal(t, "r730xd", f.log.last(t).server)
	require.ErrorIs(t, f.log.last(t).err, lanplus.ErrTimeout)

	f.service.Sync(t.Context())
	assert.Equal(t, logged, f.log.logged())

	servers, err := f.service.List(t.Context())
	require.NoError(t, err)
	require.Len(t, servers, 1)
	assert.True(t, servers[0].Settings.Passive)
	assert.True(t, servers[0].Running)
	assert.Empty(t, servers[0].Problem)

	events, err := f.database.Events(t.Context(), 1)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, ActionChange, events[0].Action)
	assert.Equal(t, "Changed host, passive, but the iDRAC at r730xd.example didn't take its fans back",
		events[0].Detail)
}

// TestUpdateHandoffDue covers a server switched to passive mode whose iDRAC
// didn't take the fans. gpsu keeps trying over a restart too. The message leads to
// the log for a failure without words of its own.
func TestUpdateHandoffDue(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	add(t, f, "r730xd")

	f.fleet.EXPECT().Names().Return([]string{"r730xd"})
	f.fleet.EXPECT().Replace(mock.Anything).Return(&fleet.HandoffError{
		Err: errBroken, Server: "r730xd", Address: "r730xd.example", Users: []string{"r730xd"},
	}).Once()

	changed := settings("r730xd")
	changed.Passive = true

	_, err := f.service.Update(t.Context(), admin, "r730xd", &Change{Password: "", Settings: changed})
	require.ErrorIs(t, err, ErrNotHandedBack)
	assert.Equal(t, "The settings were saved, but the iDRAC at r730xd.example didn't take its fans back. gpsu's "+
		"log has the cause. gpsu keeps trying until the iDRAC takes the fans.", refusal.Sentence(err))
}

// TestUpdateStartsStoppedServer covers changing a server the fleet does not
// run. That is one that could not start before. The change starts it.
func TestUpdateStartsStoppedServer(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	add(t, f, "r730xd")

	f.fleet.EXPECT().Names().Return(nil)
	f.fleet.EXPECT().Add(mock.Anything).Return(nil)

	_, err := f.service.Update(t.Context(), admin, "r730xd", &Change{Password: "", Settings: settings("r730xd")})
	require.NoError(t, err)
}

// TestDeleteReleaseFails covers a controller that cannot hand its fans
// back. The server is removed anyway. The message and the audit log name its
// iDRAC, because the server's settings are gone. The message also says why. The log
// keeps the failure.
func TestDeleteReleaseFails(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	add(t, f, "r730xd")

	f.fleet.EXPECT().Remove("r730xd").Return(&fleet.HandoffError{
		Err: lanplus.ErrAuthentication, Server: "r730xd", Address: "r730xd.example", Users: nil,
	})

	err := f.service.Delete(t.Context(), admin, "r730xd")
	require.ErrorIs(t, err, ErrNotHandedBack)
	require.ErrorIs(t, err, lanplus.ErrAuthentication)
	assert.Equal(t, "The iDRAC at r730xd.example didn't take its fans back. The iDRAC refused gpsu's login. Check the "+
		"login and how many sessions the iDRAC has open. gpsu keeps trying until the iDRAC takes the fans or gpsu "+
		"stops. You can also run gpsu handoff against it. Use its new address if it has one.", refusal.Sentence(err))
	assert.Equal(t, []string{"A server was removed without handing its fans back first"}, f.log.logged())
	assert.Equal(t, "r730xd", f.log.last(t).server)
	require.ErrorIs(t, f.log.last(t).err, lanplus.ErrAuthentication)

	_, err = f.database.Server(t.Context(), "r730xd")
	require.ErrorIs(t, err, store.ErrNotFound)

	events, err := f.database.Events(t.Context(), 1)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, ActionRemove, events[0].Action)
	assert.Equal(t, "Removed, but the iDRAC at r730xd.example didn't take its fans back", events[0].Detail)
}

// TestSyncLogsFailures covers a server that does not stop and one that does
// not start. Each is logged.
func TestSyncLogsFailures(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	add(t, f, "r730xd")

	f.fleet.EXPECT().Names().Return([]string{"r720"}).Times(3)
	f.fleet.EXPECT().Remove("r720").Return(errBroken)
	f.fleet.EXPECT().Add(mock.Anything).Return(errBroken)

	f.service.Sync(t.Context())
	assert.Equal(t, []string{"Stopping a server failed", "A server did not start"}, f.log.logged())
}

// TestSyncNotHandedBack covers a stored server that changed while its old
// controller can't hand its fans back. It restarts all the same. The log says
// what went wrong.
func TestSyncNotHandedBack(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	add(t, f, "r730xd")

	stored, err := f.database.Server(t.Context(), "r730xd")
	require.NoError(t, err)

	stored.Updated = stored.Updated.Add(time.Minute)
	require.NoError(t, f.database.UpdateServer(t.Context(), &stored))

	f.fleet.EXPECT().Names().Return([]string{"r730xd"})
	f.fleet.EXPECT().Replace(mock.Anything).Return(&fleet.HandoffError{
		Err: errBroken, Server: "r730xd", Address: "r730xd.example", Users: []string{"r730xd"},
	}).Once()

	f.service.Sync(t.Context())
	assert.Equal(t, []string{"A server restarted without handing its fans back first"}, f.log.logged())

	found, err := f.service.Get(t.Context(), "r730xd")
	require.NoError(t, err)
	assert.True(t, found.Running)
}

// TestSyncKeepsEarlierController covers stored settings that don't resolve, such as
// ones a restore brought back. The server keeps running from the settings it had.
// The list says so and why.
func TestSyncKeepsEarlierController(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		settings string
		want     string
	}{
		"no Vault": {
			settings: `{"host": "idrac.example", "passive": true, "passwordVault": {"path": "lab", "key": "password"}}`,
			want:     problemEarlier + problemNoVault,
		},
		"unreadable": {settings: "{", want: problemEarlier + problemUnreadable},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t)
			add(t, f, "r730xd")

			stored, err := f.database.Server(t.Context(), "r730xd")
			require.NoError(t, err)

			stored.Settings = test.settings
			require.NoError(t, f.database.UpdateServer(t.Context(), &stored))

			running := mocks.NewMockFleet(t)
			running.EXPECT().Names().Return([]string{"r730xd"})
			running.EXPECT().Controller("r730xd").Return(new(control.Controller), true)

			f.service.cfg.Fleet = running

			f.service.Sync(t.Context())
			assert.Equal(t, []string{"A server did not start"}, f.log.logged())

			servers, err := f.service.List(t.Context())
			require.NoError(t, err)
			require.Len(t, servers, 1)
			assert.True(t, servers[0].Running)
			assert.Equal(t, test.want, servers[0].Problem)
		})
	}
}

// TestUpdateRunsWhileRestarting covers an admin who fixes stored settings that
// didn't resolve. The server ran from its earlier settings until then. The fleet
// has no controller for it while it restarts. It counts as running all the same.
func TestUpdateRunsWhileRestarting(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	add(t, f, "r730xd")

	stored, err := f.database.Server(t.Context(), "r730xd")
	require.NoError(t, err)

	stored.Settings = `{"host": "idrac.example", "passwordVault": {"path": "lab", "key": "password"}}`
	require.NoError(t, f.database.UpdateServer(t.Context(), &stored))

	f.fleet.EXPECT().Names().Return([]string{"r730xd"})
	f.service.Sync(t.Context())

	f.fleet.EXPECT().Replace(mock.Anything).RunAndReturn(func(*fleet.Spec) error {
		servers, listErr := f.service.List(t.Context())
		require.NoError(t, listErr)
		require.Len(t, servers, 1)
		assert.True(t, servers[0].Running)
		assert.Empty(t, servers[0].Problem)

		return nil
	}).Once()

	_, err = f.service.Update(t.Context(), admin, "r730xd", &Change{Password: "calvin", Settings: settings("r730xd")})
	require.NoError(t, err)
}

// TestAuditFails covers an audit log that cannot be written. The change
// stands. The failure is logged.
func TestAuditFails(t *testing.T) {
	t.Parallel()

	database := mocks.NewMockStore(t)
	database.EXPECT().CreateServer(mock.Anything, mock.Anything).Return(nil)
	database.EXPECT().Audit(mock.Anything, mock.Anything).Return(errBroken)
	database.EXPECT().Servers(mock.Anything).Return(nil, nil).Once()

	running := mocks.NewMockFleet(t)
	running.EXPECT().Add(mock.Anything).Return(nil)
	running.EXPECT().Controller(mock.Anything).Return(nil, false).Maybe()

	log := &warnings{}
	service := New(Config{
		Store: database, Fleet: running, Keys: keyring(t, "a"), Secrets: nil, Log: log, Now: time.Now, Passive: false,
	})

	_, err := service.Create(t.Context(), admin, &Change{Password: "calvin", Settings: settings("r730xd")})
	require.NoError(t, err)
	assert.Equal(t, []string{"Writing the audit log failed"}, log.logged())
}

// TestChanged covers naming what a change altered. A change of nothing
// says so. Moving the password to Vault counts as a password change.
func TestChanged(t *testing.T) {
	t.Parallel()

	sealed := &store.Server{Settings: `{"host": "a"}`, SealedPassword: []byte("x")}
	inVault := &store.Server{Settings: `{"host": "a", "passwordVault": {"path": "p"}}`, SealedPassword: nil}

	assert.Equal(t, []string{"nothing"}, changed(sealed, sealed, ""))
	assert.Equal(t, []string{"password", "passwordVault"}, changed(sealed, inVault, ""))
	assert.Equal(t, []string{"password", "passwordVault"}, changed(inVault, sealed, ""))
}
