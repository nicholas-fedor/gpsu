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
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// TestImport covers importing the configuration file's accounts. Each keeps
// its subject and signs in with its password. The file's role becomes the
// role set in gpsu. A role an admin set first wins. An account the store
// already has stays as it is. A second import does nothing.
func TestImport(t *testing.T) {
	t.Parallel()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	hash, err := password.Parse(referenceHash)
	require.NoError(t, err)

	now := time.UnixMilli(1_000_000)

	// The file's admin signed in before. Their sign-in recorded the file's
	// role as their group role.
	_, _, err = database.SeeUser(t.Context(), store.Sighting{
		Subject: "local:admin", Name: "admin", Email: "", GroupRole: "admin",
	}, now)
	require.NoError(t, err)

	// An admin set the operator's role in gpsu before the import.
	_, _, err = database.SeeUser(t.Context(), store.Sighting{
		Subject: "local:ops", Name: "ops", Email: "", GroupRole: "operator",
	}, now)
	require.NoError(t, err)

	viewer := "viewer"

	_, err = database.ChangeUser(t.Context(), "local:ops", store.UserChange{RoleOverride: &viewer, Disabled: nil})
	require.NoError(t, err)

	file := []FileAccount{
		{Username: "admin", Role: auth.RoleAdmin, Hash: hash},
		{Username: "ops", Role: auth.RoleOperator, Hash: hash},
	}

	added, err := Import(t.Context(), database, file, now)
	require.NoError(t, err)
	assert.Equal(t, []string{"admin", "ops"}, added)

	service, err := New(&Config{Limits: defaultLimits(t), Store: database, Owners: database, Log: nil, Now: nil})
	require.NoError(t, err)

	identity, err := service.SignIn(t.Context(), "admin", rightPassword)
	require.NoError(t, err)
	assert.Equal(t, "local:admin", identity.Subject)

	// The sign-in records the identity's empty group role. The role set in
	// gpsu keeps the admin an admin.
	_, _, err = database.SeeUser(t.Context(), store.Sighting{
		Subject: identity.Subject, Name: identity.Name, Email: "", GroupRole: string(identity.GroupRole),
	}, now.Add(time.Hour))
	require.NoError(t, err)

	for subject, role := range map[string]string{"local:admin": "admin", "local:ops": "viewer"} {
		user, found, userErr := database.User(t.Context(), subject)
		require.NoError(t, userErr)
		require.True(t, found)
		assert.Equal(t, role, user.RoleOverride, subject)
	}

	owners, err := database.EligibleOwners(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{"local:admin"}, owners, "the imported admin may own gpsu")

	added, err = Import(t.Context(), database, append(file, FileAccount{Username: "late", Role: auth.RoleAdmin, Hash: hash}),
		now)
	require.NoError(t, err)
	assert.Empty(t, added, "the import runs once")

	_, found, err := database.Account(t.Context(), "late")
	require.NoError(t, err)
	assert.False(t, found)
}

// TestImportSkipsTaken covers an account the store already has. The import
// leaves it as it is.
func TestImportSkipsTaken(t *testing.T) {
	t.Parallel()

	service, database := newManaged(t)

	_, err := service.Add(t.Context(), "local:admin", NewAccount{Username: "riley", Name: "", Role: "viewer"})
	require.NoError(t, err)

	require.NoError(t, database.DeleteSetting(t.Context(), importedSetting))

	hash, err := password.Parse(referenceHash)
	require.NoError(t, err)

	added, err := Import(t.Context(), database, []FileAccount{{Username: "riley", Role: auth.RoleAdmin, Hash: hash}},
		time.Now())
	require.NoError(t, err)
	assert.Empty(t, added)

	kind, err := service.Kind(t.Context(), "local:riley")
	require.NoError(t, err)
	assert.Equal(t, KindPending, kind, "the account still waits for its own password")
}

// TestImportRejects covers an invalid username. Nothing is imported.
func TestImportRejects(t *testing.T) {
	t.Parallel()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	_, err = Import(t.Context(), database, []FileAccount{{Username: "Admin", Role: auth.RoleAdmin}}, time.Now())
	require.ErrorIs(t, err, ErrUsername)

	_, err = database.Setting(t.Context(), importedSetting)
	require.ErrorIs(t, err, store.ErrNotFound, "a failed import runs again at the next start")
}
