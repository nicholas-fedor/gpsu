// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package accounts

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Passwords of the tests. Each is long enough for a new password.
const (
	firstPassword  = "first long enough passphrase"
	secondPassword = "second long enough passphrase"
)

// addAdmin adds the local account admin with a password hash and the admin
// role.
//
// Parameters:
//   - t: the test.
//   - database: the store.
//   - hash: the password hash.
func addAdmin(t *testing.T, database *store.Store, hash string) {
	t.Helper()

	now := time.Now()

	require.NoError(t, database.CreateAccount(t.Context(), &store.NewAccount{
		Account: store.Account{
			Created: now, Changed: time.Time{}, Subject: "local:admin", Username: "admin", CreatedBy: "setup",
			PasswordHash: "",
		},
		Name: "", Role: "admin",
		Link: store.SetupLink{Created: now, Expires: now.Add(time.Hour), Subject: "local:admin", SecretHash: []byte("x")},
	}))
	require.NoError(t, database.ChangePassword(t.Context(), "local:admin", hash, now, ""))
}

// newManaged returns a service over a fresh store. The store holds the admin
// account "admin" imported from the configuration file.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *Service: the service.
//   - *store.Store: its store.
func newManaged(t *testing.T) (*Service, *store.Store) {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	addAdmin(t, database, referenceHash)

	service, err := New(&Config{Limits: defaultLimits(t), Store: database, Owners: database, Log: nil, Now: time.Now})
	require.NoError(t, err)

	return service, database
}

// TestAddAndSetUp covers an admin adding an account and the user setting a
// password through its link. Before setup the account cannot sign in. The
// link works once. The password then signs in under the account's name.
func TestAddAndSetUp(t *testing.T) {
	t.Parallel()

	service, database := newManaged(t)

	link, err := service.Add(t.Context(), "local:admin", NewAccount{Username: " Riley ", Name: "Riley Park", Role: "viewer"})
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(SetupLinkLifetime), link.Expires, time.Minute)

	kind, err := service.Kind(t.Context(), "local:riley")
	require.NoError(t, err)
	assert.Equal(t, KindPending, kind)

	_, err = service.SignIn(t.Context(), "riley", "")
	require.ErrorIs(t, err, ErrRefused, "no password before setup")

	pending, err := service.Setup(t.Context(), link.Secret)
	require.NoError(t, err)
	assert.Equal(t, Pending{Expires: link.Expires.Truncate(time.Millisecond), Username: "riley", Name: "Riley Park"},
		Pending{Expires: pending.Expires.Truncate(time.Millisecond), Username: pending.Username, Name: pending.Name})

	_, err = service.CompleteSetup(t.Context(), link.Secret, firstPassword, secondPassword)
	require.ErrorIs(t, err, ErrMismatch)

	_, err = service.CompleteSetup(t.Context(), link.Secret, "short", "short")
	require.ErrorIs(t, err, password.ErrTooShort)

	identity, err := service.CompleteSetup(t.Context(), link.Secret, firstPassword, firstPassword)
	require.NoError(t, err)
	assert.Equal(t, "local:riley", identity.Subject)
	assert.Equal(t, "Riley Park", identity.Name)
	assert.Equal(t, auth.LocalIssuer, identity.Issuer)

	_, err = service.Setup(t.Context(), link.Secret)
	require.ErrorIs(t, err, ErrLinkUsed, "a link works once")

	identity, err = service.SignIn(t.Context(), "riley", firstPassword)
	require.NoError(t, err)
	assert.Equal(t, "Riley Park", identity.Name)
	assert.Empty(t, identity.GroupRole, "the role set in gpsu decides")
	assert.True(t, service.Known(t.Context(), "riley"))

	events, err := database.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, actionPasswordSet, events[0].Action)
	assert.Equal(t, actionUserCreated, events[1].Action)
	assert.Equal(t, "local:admin", events[1].Actor)
}

// TestAddRefuses covers accounts an admin cannot add. That covers usernames
// in use. It also covers an invalid username, role, or name.
func TestAddRefuses(t *testing.T) {
	t.Parallel()

	service, _ := newManaged(t)

	_, err := service.Add(t.Context(), "local:admin", NewAccount{Username: "riley", Name: "", Role: "viewer"})
	require.NoError(t, err)

	for name, test := range map[string]struct {
		want    error
		account NewAccount
	}{
		"imported": {account: NewAccount{Username: "admin", Name: "", Role: "admin"}, want: ErrTaken},
		"in use":   {account: NewAccount{Username: "riley", Name: "", Role: "admin"}, want: ErrTaken},
		"username": {account: NewAccount{Username: "a b", Name: "", Role: "admin"}, want: ErrUsername},
		"role":     {account: NewAccount{Username: "sam", Name: "", Role: "root"}, want: ErrRole},
		"name": {
			account: NewAccount{Username: "sam", Name: string(make([]rune, maxName+1)), Role: "admin"}, want: ErrName,
		},
	} {
		_, err = service.Add(t.Context(), "local:admin", test.account)
		require.ErrorIs(t, err, test.want, name)
	}

	kinds, err := service.Kinds(t.Context())
	require.NoError(t, err)
	assert.Equal(t, map[string]Kind{"local:admin": KindPassword, "local:riley": KindPending}, kinds)
}

// TestResetLink covers a reset link. The old password works until the link
// is used. Then only the new one works. A user without an account gets no
// link.
func TestResetLink(t *testing.T) {
	t.Parallel()

	service, _ := newManaged(t)

	link, err := service.Add(t.Context(), "local:admin", NewAccount{Username: "riley", Name: "", Role: "viewer"})
	require.NoError(t, err)

	_, err = service.CompleteSetup(t.Context(), link.Secret, firstPassword, firstPassword)
	require.NoError(t, err)

	reset, err := service.ResetLink(t.Context(), "local:admin", "local:riley")
	require.NoError(t, err)

	_, err = service.SignIn(t.Context(), "riley", firstPassword)
	require.NoError(t, err, "the old password works until the link is used")

	_, err = service.CompleteSetup(t.Context(), reset.Secret, secondPassword, secondPassword)
	require.NoError(t, err)

	_, err = service.SignIn(t.Context(), "riley", firstPassword)
	require.ErrorIs(t, err, ErrRefused)

	_, err = service.SignIn(t.Context(), "riley", secondPassword)
	require.NoError(t, err)

	for _, subject := range []string{"web-user", "local:nobody"} {
		_, err = service.ResetLink(t.Context(), "local:admin", subject)
		require.ErrorIs(t, err, ErrNotManaged, subject)
	}
}

// TestResetLinkOwner covers a reset link for the owner's account. Another
// admin cannot make one. The owner can.
func TestResetLinkOwner(t *testing.T) {
	t.Parallel()

	service, database := newManaged(t)

	link, err := service.Add(t.Context(), "local:admin", NewAccount{Username: "riley", Name: "", Role: "admin"})
	require.NoError(t, err)

	_, err = service.CompleteSetup(t.Context(), link.Secret, firstPassword, firstPassword)
	require.NoError(t, err)
	require.NoError(t, database.ClaimOwner(t.Context(), "local:riley", time.Now()))

	_, err = service.ResetLink(t.Context(), "local:sam", "local:riley")
	require.ErrorIs(t, err, ErrOwnerProtected)

	_, err = service.ResetLink(t.Context(), "local:riley", "local:riley")
	require.NoError(t, err)
}

// TestChangePassword covers a user changing their own password. A wrong
// current password and a confirmation that differs are refused. An account
// imported from the configuration file changes its password like any other.
func TestChangePassword(t *testing.T) {
	t.Parallel()

	service, _ := newManaged(t)

	link, err := service.Add(t.Context(), "local:admin", NewAccount{Username: "riley", Name: "", Role: "viewer"})
	require.NoError(t, err)

	_, err = service.CompleteSetup(t.Context(), link.Secret, firstPassword, firstPassword)
	require.NoError(t, err)

	change := func(current, next, confirm string) error {
		return service.ChangePassword(t.Context(), "local:riley", "login", &Password{
			Current: secret.Secret(current), New: secret.Secret(next), Confirm: secret.Secret(confirm),
		})
	}

	require.ErrorIs(t, change("wrong", secondPassword, secondPassword), ErrCurrent)
	require.ErrorIs(t, change(firstPassword, secondPassword, firstPassword), ErrMismatch)
	require.NoError(t, change(firstPassword, secondPassword, secondPassword))

	_, err = service.SignIn(t.Context(), "riley", secondPassword)
	require.NoError(t, err)

	err = service.ChangePassword(t.Context(), "local:admin", "login", &Password{
		Current: rightPassword, New: secondPassword, Confirm: secondPassword,
	})
	require.NoError(t, err)

	err = service.ChangePassword(t.Context(), "web-user", "login", &Password{
		Current: rightPassword, New: secondPassword, Confirm: secondPassword,
	})
	require.ErrorIs(t, err, ErrNotManaged)
}

// TestWithoutStore covers a service without a store. It cannot add or set
// up accounts. No local subject has an account.
func TestWithoutStore(t *testing.T) {
	t.Parallel()

	service, err := New(&Config{Limits: defaultLimits(t), Store: nil, Owners: nil, Log: nil, Now: nil})
	require.NoError(t, err)

	_, err = service.Add(t.Context(), "local:admin", NewAccount{Username: "riley", Name: "", Role: "viewer"})
	require.ErrorIs(t, err, ErrNoStore)

	_, err = service.Setup(t.Context(), "anything")
	require.ErrorIs(t, err, ErrLinkUsed)

	kind, err := service.Kind(t.Context(), "web-user")
	require.NoError(t, err)
	assert.Equal(t, KindProvider, kind)

	kinds, err := service.Kinds(t.Context())
	require.NoError(t, err)
	assert.Empty(t, kinds)

	kind, err = service.Kind(t.Context(), "local:admin")
	require.NoError(t, err)
	assert.Equal(t, KindNone, kind)

	assert.False(t, service.Known(t.Context(), "admin"))
}
