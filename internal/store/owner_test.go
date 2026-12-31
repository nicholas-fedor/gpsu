// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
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

// accountChanges returns each change to an account that only the owner may make
// to their own.
//
// Parameters:
//   - now: when each is made.
//
// Returns:
//   - map[string]func: the changes by name. Each takes who makes it and whose
//     account it changes. Those to a login or a token change the one named
//     after the account's subject.
func accountChanges(now time.Time) map[string]func(ctx context.Context, store *Store, actor, subject string) error {
	return map[string]func(ctx context.Context, store *Store, actor, subject string) error{
		"setup link": func(ctx context.Context, store *Store, actor, subject string) error {
			return store.SaveSetupLink(ctx, actor, &SetupLink{
				Created: now, Expires: now.Add(time.Hour), Subject: subject, SecretHash: []byte("reset-" + subject),
			})
		},
		"second factors": func(ctx context.Context, store *Store, actor, subject string) error {
			return store.DeleteSecondFactors(ctx, actor, subject)
		},
		"sign out": func(ctx context.Context, store *Store, actor, subject string) error {
			return store.SignOutEverywhere(ctx, actor, subject, now)
		},
		"login": func(ctx context.Context, store *Store, actor, subject string) error {
			_, err := store.RevokeLogin(ctx, actor, subject, "login-"+subject)

			return err
		},
		"token": func(ctx context.Context, store *Store, actor, subject string) error {
			_, err := store.DeleteToken(ctx, actor, subject, "token-"+subject)

			return err
		},
	}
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

// TestOwnerProtected covers changes to the owner's account. Each is refused
// when someone else makes it. The owner may make each. Without an owner,
// anyone may. The protection follows a transfer.
func TestOwnerProtected(t *testing.T) {
	t.Parallel()

	now := time.UnixMilli(clockMs + 2_000_000)

	for _, database := range backends {
		for name, change := range accountChanges(now) {
			t.Run(string(database.driver)+" "+name, func(t *testing.T) {
				t.Parallel()

				store := storeOf(t, database)

				for _, username := range []string{"nick", "sam", "riley"} {
					subject := "local:" + username

					addLocal(t, store, username, "admin")
					require.NoError(t, store.CreateLogin(t.Context(), browserLogin("login-"+subject, subject, now)))
					require.NoError(t, store.CreateToken(t.Context(), &Token{
						Created: now, Expires: now.Add(time.Hour), LastUsed: time.Time{}, ID: "token-" + subject,
						Subject: subject, Name: "cron", SecretHash: []byte(username),
					}))
				}

				require.NoError(t, change(t.Context(), store, "local:sam", "local:riley"), "gpsu has no owner")
				require.NoError(t, store.ClaimOwner(t.Context(), "local:nick", now))

				require.ErrorIs(t, change(t.Context(), store, "local:sam", "local:nick"), ErrOwnerProtected)

				require.NoError(t, store.TransferOwner(t.Context(), "local:nick", "local:sam", now))
				require.ErrorIs(t, change(t.Context(), store, "local:nick", "local:sam"), ErrOwnerProtected)
				require.NoError(t, change(t.Context(), store, "local:sam", "local:sam"))
				require.NoError(t, change(t.Context(), store, "local:sam", "local:nick"))
			})
		}
	}
}

// TestGuardHoldsTransfer covers an ownership transfer that starts after a
// change to an account passed the owner check. It waits until the change is
// done. The change therefore never reaches an account whose user already owns
// gpsu.
func TestGuardHoldsTransfer(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 2_000_000)

			addLocal(t, store, "nick", "admin")
			addLocal(t, store, "sam", "admin")
			require.NoError(t, store.ClaimOwner(t.Context(), "local:nick", now))

			transferred := make(chan error, 1)

			require.NoError(t, store.inTx(t.Context(), nil, "change", func(tx *sql.Tx) error {
				require.NoError(t, store.guardOwnerIn(t.Context(), tx, "local:alex", "local:sam"))

				go func() { transferred <- store.TransferOwner(t.Context(), "local:nick", "local:sam", now) }()

				time.Sleep(200 * time.Millisecond)
				assert.Empty(t, transferred, "the transfer waits for the change")

				return nil
			}))

			require.NoError(t, <-transferred)
		})
	}
}

// TestNewOwnerEndsSetupLink covers a setup link that an admin made for a user
// before the user became the owner. It stops working when the user claims gpsu
// and when the owner hands it over. Another user's link keeps working.
func TestNewOwnerEndsSetupLink(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 2_000_000)

			for _, username := range []string{"nick", "sam", "riley"} {
				addLocal(t, store, username, "admin")
				require.NoError(t, store.SaveSetupLink(t.Context(), "local:alex", &SetupLink{
					Created: now, Expires: now.Add(time.Hour), Subject: "local:" + username,
					SecretHash: []byte("reset-" + username),
				}))
			}

			require.NoError(t, store.ClaimOwner(t.Context(), "local:nick", now))

			_, err := store.UseSetupLink(t.Context(), []byte("reset-nick"), testHash, now)
			require.ErrorIs(t, err, ErrNotFound)

			require.NoError(t, store.TransferOwner(t.Context(), "local:nick", "local:sam", now))

			_, err = store.UseSetupLink(t.Context(), []byte("reset-sam"), testHash, now)
			require.ErrorIs(t, err, ErrNotFound)

			_, err = store.UseSetupLink(t.Context(), []byte("reset-riley"), testHash, now)
			require.NoError(t, err)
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
