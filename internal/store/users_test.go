// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// see records a sign-in of a user with a group role.
//
// Parameters:
//   - t: the test.
//   - store: the store.
//   - subject: the user.
//   - groupRole: the group role.
//   - now: the time.
//
// Returns:
//   - User: the user.
func see(t *testing.T, store *Store, subject, groupRole string, now time.Time) User {
	t.Helper()

	user, _, err := store.SeeUser(t.Context(), Sighting{
		Subject: subject, Name: "Name " + subject, Email: subject + "@example.com", GroupRole: groupRole,
	}, now)
	require.NoError(t, err)

	return user
}

// TestUserRole covers a user's role. A role set in gpsu wins over the one
// their groups give.
func TestUserRole(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "viewer", (&User{GroupRole: "viewer", RoleOverride: ""}).Role())
	assert.Equal(t, "admin", (&User{GroupRole: "viewer", RoleOverride: "admin"}).Role())
	assert.Empty(t, (&User{GroupRole: "", RoleOverride: ""}).Role())
}

// TestSeeUser covers a user's first and later sign-ins. The user is created
// once. Later sign-ins refresh the details and move last-seen at most once a
// minute.
func TestSeeUser(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			start := time.UnixMilli(clockMs + 1_000_000)

			user, created, err := store.SeeUser(t.Context(),
				Sighting{Subject: "u", Name: "Nick", Email: "n@example.com", GroupRole: "viewer"}, start)
			require.NoError(t, err)
			assert.True(t, created)
			assert.Equal(t, User{
				Created: start, LastSeen: start, NotBefore: time.Time{}, Subject: "u", Name: "Nick",
				Email: "n@example.com", GroupRole: "viewer", RoleOverride: "", Disabled: false,
			}, user)

			user, created, err = store.SeeUser(t.Context(),
				Sighting{Subject: "u", Name: "Nick", Email: "n@example.com", GroupRole: "viewer"},
				start.Add(30*time.Second))
			require.NoError(t, err)
			assert.False(t, created)
			assert.Equal(t, start, user.LastSeen, "seen again within a minute")

			user, _, err = store.SeeUser(t.Context(),
				Sighting{Subject: "u", Name: "Nick F", Email: "n@example.com", GroupRole: "admin"},
				start.Add(40*time.Second))
			require.NoError(t, err)
			assert.Equal(t, "Nick F", user.Name, "changed details are written at once")
			assert.Equal(t, "admin", user.GroupRole)

			_, found, err := store.User(t.Context(), "nobody")
			require.NoError(t, err)
			assert.False(t, found)

			see(t, store, "a", "", start)

			users, err := store.Users(t.Context())
			require.NoError(t, err)
			require.Len(t, users, 2)
			assert.Equal(t, "Name a", users[0].Name)
		})
	}
}

// TestChangeUser covers setting and clearing a role and disabling a user. It
// also covers refusing any change that would leave no enabled admin.
func TestChangeUser(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 1_000_000)
			see(t, store, "group-admin", "admin", now)
			see(t, store, "viewer", "viewer", now)

			admin, viewer, none, disabled := "admin", "viewer", "", true

			user, err := store.ChangeUser(t.Context(), "viewer", UserChange{RoleOverride: &admin, Disabled: nil})
			require.NoError(t, err)
			assert.Equal(t, "admin", user.RoleOverride)

			user, err = store.ChangeUser(t.Context(), "group-admin",
				UserChange{RoleOverride: &viewer, Disabled: nil})
			require.NoError(t, err, "another admin remains")
			assert.Equal(t, "viewer", user.RoleOverride)

			_, err = store.ChangeUser(t.Context(), "viewer", UserChange{RoleOverride: nil, Disabled: &disabled})
			require.ErrorIs(t, err, ErrLastAdmin, "disabling the last admin")

			_, err = store.ChangeUser(t.Context(), "viewer", UserChange{RoleOverride: &none, Disabled: nil})
			require.ErrorIs(t, err, ErrLastAdmin, "demoting the last admin to their group role")

			user, err = store.ChangeUser(t.Context(), "group-admin", UserChange{RoleOverride: &none, Disabled: nil})
			require.NoError(t, err, "restoring a group admin")
			assert.Empty(t, user.RoleOverride)

			user, err = store.ChangeUser(t.Context(), "viewer", UserChange{RoleOverride: &none, Disabled: &disabled})
			require.NoError(t, err)
			assert.True(t, user.Disabled)

			_, err = store.ChangeUser(t.Context(), "nobody", UserChange{RoleOverride: &none, Disabled: nil})
			require.ErrorIs(t, err, ErrNotFound)
		})
	}
}

// TestChangeUserWithoutAdmins covers a deployment with no admin yet: changes
// are not held up by the last-admin rule.
func TestChangeUserWithoutAdmins(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			see(t, store, "u", "viewer", time.UnixMilli(0))

			disabled := true

			_, err := store.ChangeUser(t.Context(), "u", UserChange{RoleOverride: nil, Disabled: &disabled})
			require.NoError(t, err)
		})
	}
}

// TestSignOutEverywhere covers ending every login of a user.
func TestSignOutEverywhere(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 1_000_000)
			see(t, store, "u", "viewer", now)
			require.NoError(t, store.CreateLogin(t.Context(), browserLogin("l1", "u", now)))

			require.NoError(t, store.SignOutEverywhere(t.Context(), "admin", "u", now.Add(time.Minute)))

			user, _, err := store.User(t.Context(), "u")
			require.NoError(t, err)
			assert.Equal(t, now.Add(time.Minute), user.NotBefore)

			login, _, err := store.Login(t.Context(), "l1")
			require.NoError(t, err)
			assert.True(t, login.Revoked)

			require.ErrorIs(t, store.SignOutEverywhere(t.Context(), "admin", "nobody", now), ErrNotFound)
		})
	}
}

// TestSignOutProviderUsers covers ending the identity provider's users'
// logins. A local account keeps its own.
func TestSignOutProviderUsers(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 5_000_000)

			see(t, store, "oidc-user", "viewer", now)
			addLocal(t, store, "nick", "admin")

			require.NoError(t, store.SignOutProviderUsers(t.Context(), now))

			provider, _, err := store.User(t.Context(), "oidc-user")
			require.NoError(t, err)
			assert.Equal(t, now.UnixMilli(), provider.NotBefore.UnixMilli())

			local, _, err := store.User(t.Context(), "local:nick")
			require.NoError(t, err)
			assert.True(t, local.NotBefore.Before(now), "a local account keeps its logins")
		})
	}
}
