// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Issuers of the tests.
const (
	webIssuer = "https://auth.example/application/o/gpsu/"
	cliIssuer = "https://auth.example/application/o/gpsu-cli/"
)

// client is the tests' client.
var client = Client{UserAgent: "test", Address: "192.0.2.1"}

// fixture is a service over a temporary store and a clock the test sets.
type fixture struct {
	// service is the service.
	service *Service

	// store is the store.
	store *store.Store

	// now is the service's clock.
	now time.Time
}

// newFixture returns a service over a new store.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T) *fixture {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	fix := &fixture{service: nil, store: database, now: time.Unix(1_000_000, 0)}
	now := func() time.Time { return fix.now }
	fix.service = New(Config{
		Access: access.New(access.Config{Store: database, Now: now, Log: discard{}}),
		Store:  database, Now: now, Log: discard{}, Limits: signin.New(signin.Config{Store: database, Log: discard{}, Now: now}),
	})

	return fix
}

// identity returns an identity issued now.
//
// Parameters:
//   - subject: the user.
//   - issuer: the issuer.
//   - groupRole: the group role.
//   - loginKey: the sign-in's key.
//
// Returns:
//   - *auth.Identity: the identity.
func (f *fixture) identity(subject, issuer string, groupRole auth.Role, loginKey string) *auth.Identity {
	return &auth.Identity{
		IssuedAt: f.now, Expires: f.now.Add(time.Hour), Subject: subject, Issuer: issuer, Name: "Name " + subject,
		Email: subject + "@example.com", GroupRole: groupRole, LoginKey: loginKey,
	}
}

// signIn signs a user in with a browser.
//
// Parameters:
//   - t: the test.
//   - subject: the user.
//   - groupRole: the group role.
//
// Returns:
//   - Caller: the signed-in user.
func (f *fixture) signIn(t *testing.T, subject string, groupRole auth.Role) Caller {
	t.Helper()

	caller, err := f.service.SignIn(t.Context(), f.identity(subject, webIssuer, groupRole, ""), client)
	require.NoError(t, err)

	return caller
}

// TestSignInAndBrowser covers a browser sign-in. The user is created once and
// starts with their group role. Their session works until it is revoked or
// expires. A session in use outlives the 12-hour idle timeout. One unused
// that long expires.
func TestSignInAndBrowser(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	caller := fix.signIn(t, "u", auth.RoleOperator)
	assert.Equal(t, ViaBrowser, caller.Via)
	assert.Equal(t, auth.RoleOperator, caller.User.Role)
	require.NotEmpty(t, caller.LoginID)

	again, err := fix.service.Browser(t.Context(), caller.LoginID)
	require.NoError(t, err)
	assert.Equal(t, "u", again.User.Subject)

	events, err := fix.store.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, actionUserCreated, events[0].Action)

	fix.signIn(t, "u", auth.RoleOperator)

	events, err = fix.store.Events(t.Context(), 10)
	require.NoError(t, err)
	assert.Len(t, events, 1, "a user is created once")

	require.NoError(t, fix.service.RevokeLogin(t.Context(), "u", "u", caller.LoginID))

	_, err = fix.service.Browser(t.Context(), caller.LoginID)
	require.ErrorIs(t, err, ErrSignedOut)

	other := fix.signIn(t, "u", auth.RoleOperator)

	for range 2 {
		fix.now = fix.now.Add(12*time.Hour - time.Hour)

		_, err = fix.service.Browser(t.Context(), other.LoginID)
		require.NoError(t, err, "each use moves the idle timeout")
	}

	fix.now = fix.now.Add(12 * time.Hour)

	_, err = fix.service.Browser(t.Context(), other.LoginID)
	require.ErrorIs(t, err, ErrSignedOut, "expired")

	_, err = fix.service.Browser(t.Context(), "unknown")
	require.ErrorIs(t, err, ErrSignedOut)
}

// TestSignInNoAccess covers a user with no role. The user is recorded. An
// admin can then grant one. The user gets no session.
func TestSignInNoAccess(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	_, err := fix.service.SignIn(t.Context(), fix.identity("u", webIssuer, "", ""), client)
	require.ErrorIs(t, err, ErrNoAccess)

	user, err := fix.service.Get(t.Context(), "u")
	require.NoError(t, err)
	assert.Empty(t, user.Role)

	fix.signIn(t, "admin", auth.RoleAdmin)

	_, err = fix.service.Change(t.Context(), "admin", "u", Change{Role: new(auth.RoleViewer), Disabled: nil})
	require.NoError(t, err)

	caller := fix.signIn(t, "u", "")
	assert.Equal(t, auth.RoleViewer, caller.User.Role, "the role set in gpsu wins")
}

// TestChangeTakesEffectAtOnce covers disabling and demoting a signed-in user:
// their very next request is decided by the change.
func TestChangeTakesEffectAtOnce(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.signIn(t, "admin", auth.RoleAdmin)
	caller := fix.signIn(t, "u", auth.RoleOperator)
	disabled, enabled := true, false

	user, err := fix.service.Change(t.Context(), "admin", "u", Change{Role: new(auth.RoleViewer), Disabled: nil})
	require.NoError(t, err)
	assert.Equal(t, auth.RoleViewer, user.Role)
	assert.Equal(t, auth.RoleOperator, user.GroupRole)

	again, err := fix.service.Browser(t.Context(), caller.LoginID)
	require.NoError(t, err)
	assert.Equal(t, auth.RoleViewer, again.User.Role)

	_, err = fix.service.Change(t.Context(), "admin", "u", Change{Role: nil, Disabled: &disabled})
	require.NoError(t, err)

	_, err = fix.service.Browser(t.Context(), caller.LoginID)
	require.ErrorIs(t, err, ErrNoAccess)

	_, err = fix.service.Change(t.Context(), "admin", "u", Change{Role: new(auth.Role("")), Disabled: &enabled})
	require.NoError(t, err)

	again, err = fix.service.Browser(t.Context(), caller.LoginID)
	require.NoError(t, err)
	assert.Equal(t, auth.RoleOperator, again.User.Role, "the group role again")

	_, err = fix.service.Change(t.Context(), "admin", "admin", Change{Role: nil, Disabled: &disabled})
	require.ErrorIs(t, err, ErrLastAdmin)

	_, err = fix.service.Change(t.Context(), "admin", "u", Change{Role: new(auth.Role("root")), Disabled: nil})
	require.ErrorIs(t, err, ErrInvalid)

	_, err = fix.service.Change(t.Context(), "admin", "nobody", Change{Role: nil, Disabled: &disabled})
	require.ErrorIs(t, err, ErrNotFound)

	listed, err := fix.service.List(t.Context())
	require.NoError(t, err)
	assert.Len(t, listed, 2)

	_, err = fix.service.Get(t.Context(), "nobody")
	require.ErrorIs(t, err, ErrNotFound)
}

// TestCLI covers command-line tokens. A token is refused for a user who never
// signed in with a browser. Tokens are grouped by sign-in. A token is refused
// once its sign-in is revoked or the user signs out everywhere.
func TestCLI(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	_, err := fix.service.CLI(t.Context(), fix.identity("u", cliIssuer, auth.RoleViewer, "sid:a"), client)
	require.ErrorIs(t, err, ErrNotRegistered)

	fix.signIn(t, "u", auth.RoleViewer)

	first, err := fix.service.CLI(t.Context(), fix.identity("u", cliIssuer, auth.RoleViewer, "sid:a"), client)
	require.NoError(t, err)
	assert.Equal(t, ViaCLI, first.Via)
	require.NotEmpty(t, first.LoginID)

	refreshed, err := fix.service.CLI(t.Context(), fix.identity("u", cliIssuer, auth.RoleViewer, "sid:a"), client)
	require.NoError(t, err)
	assert.Equal(t, first.LoginID, refreshed.LoginID, "a refreshed token belongs to the same sign-in")

	require.NoError(t, fix.service.RevokeLogin(t.Context(), "u", "u", first.LoginID))

	_, err = fix.service.CLI(t.Context(), fix.identity("u", cliIssuer, auth.RoleViewer, "sid:a"), client)
	require.ErrorIs(t, err, ErrSignedOut)

	keyless, err := fix.service.CLI(t.Context(), fix.identity("u", cliIssuer, auth.RoleViewer, ""), client)
	require.NoError(t, err)
	assert.Empty(t, keyless.LoginID)

	_, err = fix.service.CLI(t.Context(), fix.identity("u", cliIssuer, "", "sid:b"), client)
	require.ErrorIs(t, err, ErrNoAccess, "the groups no longer give a role")

	stale := fix.identity("u", cliIssuer, auth.RoleViewer, "sid:c")

	require.NoError(t, fix.service.SignOutEverywhere(t.Context(), "u", "u"))

	_, err = fix.service.CLI(t.Context(), stale, client)
	require.ErrorIs(t, err, ErrSignedOut, "issued in the same second as the sign-out")

	fix.now = fix.now.Add(time.Second)

	_, err = fix.service.CLI(t.Context(), fix.identity("u", cliIssuer, auth.RoleViewer, "sid:d"), client)
	require.NoError(t, err, "a token issued after the sign-out")
}

// TestTokens covers personal API tokens. The secret works once created. It
// stops working when it is wrong, deleted, or expired. It also stops after
// its owner signs out everywhere or loses access.
func TestTokens(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.signIn(t, "admin", auth.RoleAdmin)
	fix.signIn(t, "u", auth.RoleOperator)

	token, secret, err := fix.service.CreateToken(t.Context(), "u", " cron ", 24*time.Hour)
	require.NoError(t, err)
	assert.Equal(t, "cron", token.Name)
	assert.Contains(t, secret, TokenPrefix+token.ID+"_")

	caller, err := fix.service.Token(t.Context(), secret)
	require.NoError(t, err)
	assert.Equal(t, ViaToken, caller.Via)
	assert.Equal(t, token.ID, caller.TokenID)
	assert.Equal(t, auth.RoleOperator, caller.User.Role, "the owner's current role")

	listed, err := fix.service.Tokens(t.Context(), "u")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.NotNil(t, listed[0].LastUsed)

	for _, raw := range []string{secret + "x", "gpsu_" + token.ID, "gpsu_nope_secret", "not-a-token"} {
		_, err = fix.service.Token(t.Context(), raw)
		require.ErrorIs(t, err, ErrSignedOut, raw)
	}

	disabled := true

	_, err = fix.service.Change(t.Context(), "admin", "u", Change{Role: nil, Disabled: &disabled})
	require.NoError(t, err)

	_, err = fix.service.Token(t.Context(), secret)
	require.ErrorIs(t, err, ErrNoAccess)

	disabled = false
	_, err = fix.service.Change(t.Context(), "admin", "u", Change{Role: nil, Disabled: &disabled})
	require.NoError(t, err)

	require.NoError(t, fix.service.SignOutEverywhere(t.Context(), "admin", "u"))

	_, err = fix.service.Token(t.Context(), secret)
	require.ErrorIs(t, err, ErrSignedOut, "a sign-out everywhere ends tokens too")

	fix.now = fix.now.Add(time.Second)

	_, fresh, err := fix.service.CreateToken(t.Context(), "u", "fresh", time.Hour)
	require.NoError(t, err)

	_, err = fix.service.Token(t.Context(), fresh)
	require.NoError(t, err)

	require.ErrorIs(t, fix.service.DeleteToken(t.Context(), "admin", "admin", token.ID), ErrNotFound,
		"a token is deleted only as its owner's")
	require.NoError(t, fix.service.DeleteToken(t.Context(), "admin", "u", token.ID))

	fix.now = fix.now.Add(2 * time.Hour)

	_, err = fix.service.Token(t.Context(), fresh)
	require.ErrorIs(t, err, ErrSignedOut, "expired")
}

// TestTokenAfterResetLink covers a personal API token of a local account whose
// owner sets a new password through a reset link. A token from before stops
// working. One made afterwards works.
func TestTokenAfterResetLink(t *testing.T) {
	t.Parallel()

	const subject = "local:riley"

	fix := newFixture(t)
	link := store.SetupLink{
		Created: fix.now, Expires: fix.now.Add(time.Hour), Subject: subject, SecretHash: []byte("reset"),
	}

	require.NoError(t, fix.store.CreateAccount(t.Context(), &store.NewAccount{
		Account: store.Account{
			Created: fix.now, Changed: time.Time{}, Subject: subject, Username: "riley", CreatedBy: "admin",
			PasswordHash: "",
		},
		Link: link, Name: "Riley Park", Role: string(auth.RoleOperator),
	}))

	_, before, err := fix.service.CreateToken(t.Context(), subject, "before", 24*time.Hour)
	require.NoError(t, err)

	_, err = fix.service.Token(t.Context(), before)
	require.NoError(t, err)

	fix.now = fix.now.Add(time.Minute)

	_, err = fix.store.UseSetupLink(t.Context(), link.SecretHash, "hash", fix.now)
	require.NoError(t, err)

	_, err = fix.service.Token(t.Context(), before)
	require.ErrorIs(t, err, ErrSignedOut, "the reset link ends earlier tokens")

	fix.now = fix.now.Add(time.Minute)

	_, after, err := fix.service.CreateToken(t.Context(), subject, "after", 24*time.Hour)
	require.NoError(t, err)

	_, err = fix.service.Token(t.Context(), after)
	require.NoError(t, err)
}

// TestCreateTokenRejects covers each token request refused.
func TestCreateTokenRejects(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.signIn(t, "u", auth.RoleViewer)

	for name, lifetime := range map[string]time.Duration{
		"":                                   time.Hour,
		string(make([]byte, maxTokenName+1)): time.Hour,
		"ok":                                 0,
		"too long":                           MaxTokenLifetime + time.Hour,
	} {
		_, _, err := fix.service.CreateToken(t.Context(), "u", name, lifetime)
		require.ErrorIs(t, err, ErrInvalid)
	}
}

// TestRevokeAndSignOutRejects covers revoking another user's login and
// signing out a user who does not exist.
func TestRevokeAndSignOutRejects(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	caller := fix.signIn(t, "u", auth.RoleViewer)
	fix.signIn(t, "v", auth.RoleViewer)

	require.ErrorIs(t, fix.service.RevokeLogin(t.Context(), "v", "v", caller.LoginID), ErrNotFound)
	require.ErrorIs(t, fix.service.SignOutEverywhere(t.Context(), "v", "nobody"), ErrNotFound)

	logins, err := fix.service.Logins(t.Context(), "u")
	require.NoError(t, err)
	assert.Len(t, logins, 1)
}

// discard drops every log message.
type discard struct{}

// Debug discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (discard) Debug(context.Context, string, ...any) {}

// Info discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (discard) Info(context.Context, string, ...any) {}

// Warn discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (discard) Warn(context.Context, string, ...any) {}
