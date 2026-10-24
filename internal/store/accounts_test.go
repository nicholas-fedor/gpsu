// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testHash stands in for an Argon2id hash. The store keeps it as it is.
const testHash = "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$a2V5"

// newAccount returns an account for riley that an admin adds at now. Its
// first setup link lasts a day.
//
// Parameters:
//   - now: when it is added.
//   - secret: its setup link's secret hash.
//
// Returns:
//   - *NewAccount: the account.
func newAccount(now time.Time, secret string) *NewAccount {
	return &NewAccount{
		Account: Account{
			Created: now, Changed: time.Time{}, Subject: "local:riley", Username: "riley", CreatedBy: "admin",
			PasswordHash: "",
		},
		Link: SetupLink{
			Created: now, Expires: now.Add(24 * time.Hour), Subject: "local:riley", SecretHash: []byte(secret),
		},
		Name: "Riley Park", Role: "viewer",
	}
}

// TestCreateAccount covers adding a local account. Its user gets the role
// set in gpsu and no group role. The account waits for its password. Its
// link works until it expires. A username or subject in use is refused.
func TestCreateAccount(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(1_000_000)

			require.NoError(t, store.CreateAccount(t.Context(), newAccount(now, "first")))

			user, found, err := store.User(t.Context(), "local:riley")
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, "Riley Park", user.Name)
			assert.Equal(t, "viewer", user.RoleOverride)
			assert.Empty(t, user.GroupRole)

			account, found, err := store.Account(t.Context(), "riley")
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, "local:riley", account.Subject)
			assert.Equal(t, "admin", account.CreatedBy)
			assert.Empty(t, account.PasswordHash)
			assert.True(t, account.Changed.IsZero())

			bySubject, found, err := store.AccountOf(t.Context(), "local:riley")
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, account, bySubject)

			_, found, err = store.Account(t.Context(), "nobody")
			require.NoError(t, err)
			assert.False(t, found)

			link, found, err := store.SetupLink(t.Context(), []byte("first"), now.Add(time.Hour))
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, "local:riley", link.Subject)

			_, found, err = store.SetupLink(t.Context(), []byte("first"), now.Add(25*time.Hour))
			require.NoError(t, err)
			assert.False(t, found, "an expired link no longer works")

			require.ErrorIs(t, store.CreateAccount(t.Context(), newAccount(now, "second")), ErrTaken)

			see(t, store, "local:breakglass", "admin", now)

			taken := newAccount(now, "third")
			taken.Account.Subject, taken.Account.Username, taken.Link.Subject = "local:breakglass", "breakglass",
				"local:breakglass"
			require.ErrorIs(t, store.CreateAccount(t.Context(), taken), ErrTaken,
				"a configuration file account already signed in under the subject")

			accounts, err := store.Accounts(t.Context())
			require.NoError(t, err)
			require.Len(t, accounts, 1)
			assert.Equal(t, "riley", accounts[0].Username)
		})
	}
}

// TestImportAccount covers keeping a configuration file's account. A user
// without a row gets one with the file's role. A user who signed in before
// keeps a role an admin set. A username or subject the store has is left
// alone.
func TestImportAccount(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(1_000_000)

			account := func(username string) *Account {
				return &Account{
					Created: now, Changed: now, Subject: "local:" + username, Username: username,
					CreatedBy: "configuration file", PasswordHash: testHash,
				}
			}

			see(t, store, "local:ops", "operator", now)

			viewer := "viewer"

			_, err := store.ChangeUser(t.Context(), "local:ops", UserChange{RoleOverride: &viewer, Disabled: nil})
			require.NoError(t, err)

			for username, want := range map[string]string{"admin": "admin", "ops": "viewer"} {
				added, importErr := store.ImportAccount(t.Context(), account(username), "admin")
				require.NoError(t, importErr)
				assert.True(t, added, username)

				user, found, userErr := store.User(t.Context(), "local:"+username)
				require.NoError(t, userErr)
				require.True(t, found)
				assert.Equal(t, want, user.RoleOverride, username)
			}

			stored, found, err := store.Account(t.Context(), "admin")
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, testHash, stored.PasswordHash)
			assert.Equal(t, "configuration file", stored.CreatedBy)

			added, err := store.ImportAccount(t.Context(), account("admin"), "viewer")
			require.NoError(t, err)
			assert.False(t, added, "an account the store has stays")

			taken := account("other")
			taken.Subject = "local:admin"

			added, err = store.ImportAccount(t.Context(), taken, "viewer")
			require.NoError(t, err)
			assert.False(t, added, "a subject the store has stays")
		})
	}
}

// TestUseSetupLink covers setting a password through a link. The link works
// once. The user's earlier logins end. A new link replaces the old one. A
// user without a local account gets no link.
func TestUseSetupLink(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(1_000_000)

			require.NoError(t, store.CreateAccount(t.Context(), newAccount(now, "first")))
			require.NoError(t, store.SaveSetupLink(t.Context(), &SetupLink{
				Created: now, Expires: now.Add(time.Hour), Subject: "local:riley", SecretHash: []byte("second"),
			}))

			_, err := store.UseSetupLink(t.Context(), []byte("first"), testHash, now)
			require.ErrorIs(t, err, ErrNotFound, "the new link replaced the first")

			require.NoError(t, store.CreateLogin(t.Context(), browserLogin("before", "local:riley", now)))

			later := now.Add(time.Minute)

			subject, err := store.UseSetupLink(t.Context(), []byte("second"), testHash, later)
			require.NoError(t, err)
			assert.Equal(t, "local:riley", subject)

			account, _, err := store.Account(t.Context(), "riley")
			require.NoError(t, err)
			assert.Equal(t, testHash, account.PasswordHash)
			assert.Equal(t, later, account.Changed)

			user, _, err := store.User(t.Context(), "local:riley")
			require.NoError(t, err)
			assert.Equal(t, later, user.NotBefore)

			logins, err := store.Logins(t.Context(), "local:riley", later)
			require.NoError(t, err)
			assert.Empty(t, logins, "the earlier login ended")

			_, err = store.UseSetupLink(t.Context(), []byte("second"), testHash, later)
			require.ErrorIs(t, err, ErrNotFound, "a link works once")

			err = store.SaveSetupLink(t.Context(), &SetupLink{
				Created: now, Expires: now.Add(time.Hour), Subject: "someone", SecretHash: []byte("x"),
			})
			require.ErrorIs(t, err, ErrNotFound)
		})
	}
}

// TestChangePassword covers a user changing their own password. The login
// that changed it stays. Every other login ends. A user without a local
// account is refused.
func TestChangePassword(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(1_000_000)

			require.NoError(t, store.CreateAccount(t.Context(), newAccount(now, "first")))
			require.NoError(t, store.CreateLogin(t.Context(), browserLogin("here", "local:riley", now)))
			require.NoError(t, store.CreateLogin(t.Context(), browserLogin("there", "local:riley", now)))

			require.NoError(t, store.ChangePassword(t.Context(), "local:riley", testHash, now, "here"))

			logins, err := store.Logins(t.Context(), "local:riley", now)
			require.NoError(t, err)
			require.Len(t, logins, 1)
			assert.Equal(t, "here", logins[0].ID)

			account, _, err := store.Account(t.Context(), "riley")
			require.NoError(t, err)
			assert.Equal(t, testHash, account.PasswordHash)

			see(t, store, "web-user", "admin", now)
			require.ErrorIs(t, store.ChangePassword(t.Context(), "web-user", testHash, now, ""), ErrNotFound)
		})
	}
}

// TestAccountsBackUp covers local accounts in a backup. A snapshot holds
// each account with its hash and leaves its link out. Restoring the users
// gives the account its password back.
func TestAccountsBackUp(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(1_000_000)

			require.NoError(t, store.CreateAccount(t.Context(), newAccount(now, "first")))
			_, err := store.UseSetupLink(t.Context(), []byte("first"), testHash, now)
			require.NoError(t, err)

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			require.Len(t, snapshot.Accounts, 1)
			assert.Equal(t, testHash, snapshot.Accounts[0].PasswordHash)

			require.NoError(t, store.ChangePassword(t.Context(), "local:riley", "changed", now, ""))
			require.NoError(t, store.Restore(t.Context(), &snapshot, Sections{
				Users: true, Settings: false, Dashboards: false, Tokens: false, Curves: false,
			}))

			account, _, err := store.Account(t.Context(), "riley")
			require.NoError(t, err)
			assert.Equal(t, testHash, account.PasswordHash, "the restore gave the password back")
		})
	}
}
