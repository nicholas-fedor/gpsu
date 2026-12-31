// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// browserLogin returns a browser login lasting a day from now.
//
// Parameters:
//   - id: its ID.
//   - subject: its user.
//   - now: when it began.
//
// Returns:
//   - *Login: the login.
func browserLogin(id, subject string, now time.Time) *Login {
	return &Login{
		Created: now, LastSeen: now, Expires: now.Add(24 * time.Hour), ID: id, Subject: subject,
		Kind: LoginBrowser, Issuer: "https://auth.example/", LoginKey: "", UserAgent: "Firefox",
		Address: "192.0.2.1", Revoked: false,
	}
}

// TestLogins covers browser logins. A login is listed while active and
// touched at most once a minute. It leaves the list once revoked or expired.
func TestLogins(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 1_000_000)
			see(t, store, "u", "viewer", now)

			require.NoError(t, store.CreateLogin(t.Context(), browserLogin("old", "u", now)))
			require.NoError(t, store.CreateLogin(t.Context(), browserLogin("new", "u", now.Add(time.Second))))

			logins, err := store.Logins(t.Context(), "u", now)
			require.NoError(t, err)
			require.Len(t, logins, 2)
			assert.Equal(t, "new", logins[0].ID)
			assert.Equal(t, "Firefox", logins[0].UserAgent)

			require.NoError(t, store.TouchLogin(t.Context(), "old", now.Add(30*time.Second), now.Add(time.Hour)))
			require.NoError(t, store.TouchLogin(t.Context(), "old", now.Add(2*time.Minute), now.Add(3*time.Hour)))

			login, found, err := store.Login(t.Context(), "old")
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, now.Add(2*time.Minute), login.LastSeen)
			assert.Equal(t, now.Add(3*time.Hour), login.Expires, "a use moves the end")

			kind, err := store.RevokeLogin(t.Context(), "admin", "u", "old")
			require.NoError(t, err)
			assert.Equal(t, LoginBrowser, kind)

			_, err = store.RevokeLogin(t.Context(), "admin", "u", "nobody")
			require.ErrorIs(t, err, ErrNotFound)

			_, err = store.RevokeLogin(t.Context(), "admin", "other", "new")
			require.ErrorIs(t, err, ErrNotFound, "the login is another user's")

			logins, err = store.Logins(t.Context(), "u", now)
			require.NoError(t, err)
			assert.Len(t, logins, 1)

			logins, err = store.Logins(t.Context(), "u", now.Add(48*time.Hour))
			require.NoError(t, err)
			assert.Empty(t, logins, "expired")

			require.NoError(t, store.Maintain(t.Context(), now.Add(48*time.Hour),
				Retention{Raw: time.Hour, Rollup: time.Hour}, idle))
			assert.Equal(t, 0, count(t, store, "logins"))

			_, found, err = store.Login(t.Context(), "old")
			require.NoError(t, err)
			assert.False(t, found)
		})
	}
}

// TestCLILogin covers a command-line sign-in seen through its tokens. Each
// sign-in gets one login. Later tokens extend its expiry. A revoked login
// stays revoked.
func TestCLILogin(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 1_000_000)
			see(t, store, "u", "viewer", now)

			sighting := func(id string, expires time.Time) *Login {
				return &Login{
					Created: time.Time{}, LastSeen: time.Time{}, Expires: expires, ID: id, Subject: "u",
					Kind: LoginCLI, Issuer: "https://auth.example/cli/", LoginKey: "sid:abc", UserAgent: "gpsu",
					Address: "", Revoked: false,
				}
			}

			first, err := store.CLILogin(t.Context(), sighting("first", now.Add(time.Hour)), now)
			require.NoError(t, err)
			assert.Equal(t, "first", first.ID)

			again, err := store.CLILogin(t.Context(), sighting("second", now.Add(2*time.Hour)), now.Add(time.Second))
			require.NoError(t, err)
			assert.Equal(t, "first", again.ID, "the same sign-in")
			assert.Equal(t, now.Add(2*time.Hour), again.Expires)

			_, err = store.RevokeLogin(t.Context(), "u", "u", "first")
			require.NoError(t, err)

			revoked, err := store.CLILogin(t.Context(), sighting("third", now.Add(3*time.Hour)), now.Add(time.Minute))
			require.NoError(t, err)
			assert.Equal(t, "first", revoked.ID)
			assert.True(t, revoked.Revoked, "a new token of a revoked sign-in stays revoked")
		})
	}
}

// TestTokens covers personal tokens. Tokens are created and read. They are
// listed until they expire and touched at most once a minute. They can also
// be deleted.
func TestTokens(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 1_000_000)
			see(t, store, "u", "viewer", now)

			token := Token{
				Created: now, Expires: now.Add(time.Hour), LastUsed: time.Time{}, ID: "t1", Subject: "u",
				Name: "cron", SecretHash: []byte{1, 2, 3},
			}
			require.NoError(t, store.CreateToken(t.Context(), &token))

			stored, found, err := store.Token(t.Context(), "t1")
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, token, stored)

			require.NoError(t, store.TouchToken(t.Context(), "t1", now.Add(2*time.Minute)))
			require.NoError(t, store.TouchToken(t.Context(), "t1", now.Add(150*time.Second)))

			tokens, err := store.Tokens(t.Context(), "u", now)
			require.NoError(t, err)
			require.Len(t, tokens, 1)
			assert.Equal(t, now.Add(2*time.Minute), tokens[0].LastUsed)

			tokens, err = store.Tokens(t.Context(), "u", now.Add(2*time.Hour))
			require.NoError(t, err)
			assert.Empty(t, tokens)

			_, err = store.DeleteToken(t.Context(), "admin", "other", "t1")
			require.ErrorIs(t, err, ErrNotFound, "the token is another user's")

			name, err := store.DeleteToken(t.Context(), "admin", "u", "t1")
			require.NoError(t, err)
			assert.Equal(t, "cron", name)

			_, err = store.DeleteToken(t.Context(), "admin", "u", "t1")
			require.ErrorIs(t, err, ErrNotFound)

			_, found, err = store.Token(t.Context(), "t1")
			require.NoError(t, err)
			assert.False(t, found)
		})
	}
}

// TestUsersClosed covers a closed database failing every read and write.
func TestUsersClosed(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			require.NoError(t, store.db.Close())

			now := time.UnixMilli(0)
			disabled := true

			_, _, err := store.SeeUser(t.Context(), Sighting{Subject: "u", Name: "", Email: "", GroupRole: ""}, now)
			require.Error(t, err)

			_, _, err = store.User(t.Context(), "u")
			require.Error(t, err)

			_, err = store.Users(t.Context())
			require.Error(t, err)

			_, err = store.ChangeUser(t.Context(), "u", UserChange{RoleOverride: nil, Disabled: &disabled})
			require.Error(t, err)
			require.Error(t, store.SignOutEverywhere(t.Context(), "admin", "u", now))
			require.Error(t, store.CreateLogin(t.Context(), browserLogin("l", "u", now)))

			_, err = store.CLILogin(t.Context(), browserLogin("l", "u", now), now)
			require.Error(t, err)

			_, _, err = store.Login(t.Context(), "l")
			require.Error(t, err)

			_, err = store.Logins(t.Context(), "u", now)
			require.Error(t, err)
			require.Error(t, store.TouchLogin(t.Context(), "l", now, now))
			require.Error(t, store.CreateToken(t.Context(), &Token{}))

			_, _, err = store.Token(t.Context(), "t")
			require.Error(t, err)

			_, err = store.Tokens(t.Context(), "u", now)
			require.Error(t, err)
			require.Error(t, store.TouchToken(t.Context(), "t", now))

			_, err = store.DeleteToken(t.Context(), "admin", "u", "t")
			require.Error(t, err)

			_, err = store.RevokeLogin(t.Context(), "admin", "u", "l")
			require.Error(t, err)
		})
	}
}

// TestExpireBrowserLogins covers setting each browser login's end. The end
// comes from when the login began and when it was last used. A revoked login
// and a command-line login keep theirs.
func TestExpireBrowserLogins(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 1_000_000)
			see(t, store, "u", "viewer", now)

			for _, id := range []string{"web", "revoked"} {
				require.NoError(t, store.CreateLogin(t.Context(), browserLogin(id, "u", now)))
			}

			cli := browserLogin("cli", "u", now)
			cli.Kind = LoginCLI
			require.NoError(t, store.CreateLogin(t.Context(), cli))

			_, err := store.RevokeLogin(t.Context(), "u", "u", "revoked")
			require.NoError(t, err)

			require.NoError(t, store.ExpireBrowserLogins(t.Context(), func(created, lastSeen time.Time) time.Time {
				return created.Add(time.Minute).Add(lastSeen.Sub(created))
			}))

			for id, want := range map[string]time.Time{
				"web": now.Add(time.Minute), "revoked": now.Add(24 * time.Hour), "cli": now.Add(24 * time.Hour),
			} {
				login, found, err := store.Login(t.Context(), id)
				require.NoError(t, err)
				require.True(t, found, id)
				assert.Equal(t, want, login.Expires, id)
			}
		})
	}
}
