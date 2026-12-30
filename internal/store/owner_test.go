// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addLocal adds a local account with a password and a role.
//
// Parameters:
//   - t: the test.
//   - store: the store.
//   - username: the account's username.
//   - role: its role.
func addLocal(t *testing.T, store *Store, username, role string) {
	t.Helper()

	now := time.UnixMilli(clockMs + 1_000_000)

	require.NoError(t, store.CreateAccount(t.Context(), &NewAccount{
		Account: Account{
			Created: now, Changed: now, Subject: "local:" + username, Username: username, CreatedBy: "setup",
			PasswordHash: testHash,
		},
		Link: SetupLink{
			Created: now, Expires: now.Add(time.Hour), Subject: "local:" + username,
			SecretHash: []byte("link-" + username),
		},
		Name: username, Role: role,
	}))
	require.NoError(t, store.ChangePassword(t.Context(), "local:"+username, testHash, now, ""))
}

// TestClaimOwner covers claiming gpsu. Only an enabled admin with a local
// password may own it. Once owned, a second claim is refused.
func TestClaimOwner(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 2_000_000)

			owner, err := store.Owner(t.Context())
			require.NoError(t, err)
			assert.Empty(t, owner)

			addLocal(t, store, "nick", "admin")
			addLocal(t, store, "sam", "operator")
			see(t, store, "oidc:jordan", "admin", now)

			require.ErrorIs(t, store.ClaimOwner(t.Context(), "local:sam", now), ErrOwnerTarget)
			require.ErrorIs(t, store.ClaimOwner(t.Context(), "oidc:jordan", now), ErrOwnerTarget,
				"the owner needs a local password")
			require.NoError(t, store.ClaimOwner(t.Context(), "local:nick", now))
			require.ErrorIs(t, store.ClaimOwner(t.Context(), "local:nick", now), ErrOwned)

			owner, err = store.Owner(t.Context())
			require.NoError(t, err)
			assert.Equal(t, "local:nick", owner)
		})
	}
}

// TestOwnerStaysAdmin covers the owner's protection in the store. Nobody can
// disable or demote the owner. Another admin can be. A transfer needs the
// owner and an eligible admin. A restore that leaves an ineligible owner is
// refused.
func TestOwnerStaysAdmin(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 2_000_000)

			addLocal(t, store, "nick", "admin")
			addLocal(t, store, "sam", "admin")
			addLocal(t, store, "riley", "viewer")
			require.NoError(t, store.ClaimOwner(t.Context(), "local:nick", now))

			disabled, operator := true, "operator"

			_, err := store.ChangeUser(t.Context(), "local:nick", UserChange{RoleOverride: nil, Disabled: &disabled})
			require.ErrorIs(t, err, ErrOwner)

			_, err = store.ChangeUser(t.Context(), "local:nick", UserChange{RoleOverride: &operator, Disabled: nil})
			require.ErrorIs(t, err, ErrOwner)

			_, err = store.ChangeUser(t.Context(), "local:sam", UserChange{RoleOverride: &operator, Disabled: nil})
			require.NoError(t, err, "another admin can be demoted")

			require.ErrorIs(t, store.TransferOwner(t.Context(), "local:sam", "local:riley", now), ErrNotOwner)
			require.ErrorIs(t, store.TransferOwner(t.Context(), "local:nick", "local:riley", now), ErrOwnerTarget)
			require.ErrorIs(t, store.TransferOwner(t.Context(), "local:nick", "local:sam", now), ErrOwnerTarget,
				"sam is an operator now")

			admin := "admin"

			_, err = store.ChangeUser(t.Context(), "local:sam", UserChange{RoleOverride: &admin, Disabled: nil})
			require.NoError(t, err)
			require.NoError(t, store.TransferOwner(t.Context(), "local:nick", "local:sam", now))

			owner, err := store.Owner(t.Context())
			require.NoError(t, err)
			assert.Equal(t, "local:sam", owner)

			_, err = store.ChangeUser(t.Context(), "local:nick", UserChange{RoleOverride: &operator, Disabled: nil})
			require.NoError(t, err, "the former owner is an ordinary admin")

			_, err = store.ChangeUser(t.Context(), "local:nick", UserChange{RoleOverride: &admin, Disabled: nil})
			require.NoError(t, err)

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)

			for i := range snapshot.Users {
				if snapshot.Users[i].Subject == "local:sam" {
					snapshot.Users[i].Disabled = true
				}
			}

			require.ErrorIs(t, store.Restore(t.Context(), "local:sam", &snapshot, Sections{Users: true}), ErrOwner)
		})
	}
}

// TestRestoreOwner covers restoring the owner's access after a change made
// outside gpsu. Only the owner is restored. Their authenticator app and
// recovery codes go. An owner without a local account is refused.
func TestRestoreOwner(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 2_000_000)

			addLocal(t, store, "nick", "admin")
			addLocal(t, store, "sam", "admin")
			require.NoError(t, store.ClaimOwner(t.Context(), "local:nick", now))

			require.NoError(t, store.exec(t.Context(), store.db,
				"UPDATE users SET disabled = TRUE, role_override = 'viewer' WHERE subject = $1", "local:nick"))
			require.NoError(t, store.PutPendingTOTP(t.Context(), &TOTPFactor{
				Created: now, Confirmed: time.Time{}, LastUsed: time.Time{}, Subject: "local:nick", KeyID: "k",
				SealedSecret: []byte("s"), LastStep: 0,
			}))
			require.NoError(t, store.ConfirmTOTP(t.Context(), "local:nick", 1, now, [][]byte{[]byte("a")}))

			require.ErrorIs(t, store.RestoreOwner(t.Context(), "local:sam"), ErrNotOwner)
			require.NoError(t, store.RestoreOwner(t.Context(), "local:nick"))

			user, found, err := store.User(t.Context(), "local:nick")
			require.NoError(t, err)
			require.True(t, found)
			assert.False(t, user.Disabled)
			assert.Equal(t, "admin", user.RoleOverride)

			_, found, err = store.TOTP(t.Context(), "local:nick")
			require.NoError(t, err)
			assert.False(t, found, "the owner adds a new app")

			left, err := store.RecoveryCodesLeft(t.Context(), "local:nick")
			require.NoError(t, err)
			assert.Zero(t, left)

			require.NoError(t, store.exec(t.Context(), store.db,
				"DELETE FROM setup_links WHERE subject = $1", "local:nick"))
			require.NoError(t, store.exec(t.Context(), store.db,
				"DELETE FROM local_accounts WHERE subject = $1", "local:nick"))
			require.ErrorIs(t, store.RestoreOwner(t.Context(), "local:nick"), ErrOwnerTarget)
		})
	}
}
