// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package owner

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// longPassword is long enough to be a password.
const longPassword = secret.Secret("correct horse battery staple")

// captured keeps what the service logs.
type captured struct {
	// mu guards code.
	mu sync.Mutex

	// code is the last setup code logged.
	code string
}

// Info keeps a logged setup code.
func (c *captured) Info(_ context.Context, _ string, args ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for i := 0; i+1 < len(args); i += 2 {
		if args[i] == keyCode {
			c.code, _ = args[i+1].(string)
		}
	}
}

// Warn discards a message.
func (*captured) Warn(context.Context, string, ...any) {}

// logged returns the last setup code logged.
//
// Returns:
//   - secret.Secret: the code.
func (c *captured) logged() secret.Secret {
	c.mu.Lock()
	defer c.mu.Unlock()

	return secret.Secret(c.code)
}

// newService returns a service over a new store.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *Service: the service.
//   - *store.Store: its store.
//   - *captured: what it logs.
func newService(t *testing.T) (*Service, *store.Store, *captured) {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	log := &captured{mu: sync.Mutex{}, code: ""}

	return New(Config{Store: database, Log: log, Now: time.Now}), database, log
}

// setupOf returns a setup with a code.
//
// Parameters:
//   - code: the setup code.
//
// Returns:
//   - *Setup: the setup.
func setupOf(code secret.Secret) *Setup {
	return &Setup{Code: code, Password: longPassword, Confirm: longPassword, Username: "Nick", Name: ""}
}

// TestSetUp covers setting up the owner. Without an owner or an eligible
// admin, a setup code is logged. A wrong code and a bad form are refused.
// The right code makes an admin who owns gpsu. The code then stops working.
// It matches whatever its case and dashes.
func TestSetUp(t *testing.T) {
	t.Parallel()

	service, database, log := newService(t)
	require.NoError(t, service.Start(t.Context()))
	require.True(t, service.Pending())

	code := log.logged()
	assert.Regexp(t, `^[A-Z2-7]{4}(-[A-Z2-7]{4}){4}$`, code.Reveal())

	_, err := service.Complete(t.Context(), setupOf("WRONG-CODE"))
	require.ErrorIs(t, err, ErrCode)

	for _, broken := range []struct {
		change func(*Setup)
		err    error
	}{
		{func(s *Setup) { s.Username = "Not ok!" }, accounts.ErrUsername},
		{func(s *Setup) { s.Confirm = "something else entirely" }, accounts.ErrMismatch},
		{func(s *Setup) { s.Password, s.Confirm = "short", "short" }, password.ErrTooShort},
	} {
		setup := setupOf(code)
		broken.change(setup)

		_, err = service.Complete(t.Context(), setup)
		require.ErrorIs(t, err, broken.err)
	}

	typed := secret.Secret(strings.ToLower(strings.ReplaceAll(code.Reveal(), "-", " ")))

	identity, err := service.Complete(t.Context(), setupOf(typed))
	require.NoError(t, err)
	assert.Equal(t, "local:nick", identity.Subject)
	assert.False(t, service.Pending())

	owner, err := database.Owner(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "local:nick", owner)

	user, found, err := database.User(t.Context(), "local:nick")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "admin", user.RoleOverride)

	_, err = service.Complete(t.Context(), setupOf(code))
	require.ErrorIs(t, err, ErrDone)

	require.NoError(t, service.Start(t.Context()))
	assert.False(t, service.Pending(), "an owned gpsu needs no setup")
}

// testHash is an Argon2id hash for an admin's local password.
const testHash = "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$a2V5"

// addAdmin adds a local admin with a password who does not own gpsu.
//
// Parameters:
//   - t: the test.
//   - database: the store.
//   - username: the admin's username.
func addAdmin(t *testing.T, database *store.Store, username string) {
	t.Helper()

	now, subject := time.Now(), "local:"+username

	require.NoError(t, database.CreateAccount(t.Context(), &store.NewAccount{
		Account: store.Account{
			Created: now, Changed: now, Subject: subject, Username: username, CreatedBy: "admin", PasswordHash: "",
		},
		Link: store.SetupLink{Created: now, Expires: now.Add(time.Hour), Subject: subject, SecretHash: []byte(username)},
		Name: username, Role: "admin",
	}))
	require.NoError(t, database.ChangePassword(t.Context(), subject, testHash, now, ""))
}

// TestStartClaims covers starting with admins but no owner. The only
// eligible admin becomes the owner without a code. With two, a code is
// logged.
func TestStartClaims(t *testing.T) {
	t.Parallel()

	service, database, log := newService(t)
	addAdmin(t, database, "nick")

	require.NoError(t, service.Start(t.Context()))
	assert.False(t, service.Pending())
	assert.Empty(t, log.logged())

	owner, err := database.Owner(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "local:nick", owner)

	two, database, log := newService(t)
	addAdmin(t, database, "nick")
	addAdmin(t, database, "sam")

	require.NoError(t, two.Start(t.Context()))
	assert.True(t, two.Pending(), "two eligible admins need a setup code")
	assert.NotEmpty(t, log.logged())

	_, err = two.Complete(t.Context(), &Setup{
		Code: log.logged(), Password: longPassword, Confirm: longPassword, Username: "sam", Name: "",
	})
	require.ErrorIs(t, err, accounts.ErrTaken)
}
