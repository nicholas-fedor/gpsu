// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package provider

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// clientSecret is the web client's secret in the tests.
const clientSecret = secret.Secret("web-client-secret")

// errDown is a provider that does not answer.
var errDown = errors.New("down")

// discard drops what the service logs.
type discard struct{}

// Info drops a message.
func (discard) Info(context.Context, string, ...any) {}

// Warn drops a message.
func (discard) Warn(context.Context, string, ...any) {}

// noVault stands in for a Vault client. Its secrets are never read.
type noVault struct{}

// Secret returns a credential that is never read.
func (noVault) Secret(vault.Ref) vault.Secret { return vault.Secret{} }

// checks records each provider checked. It fails while down is set.
type checks struct {
	// last is the last provider checked.
	last *auth.Config

	// down fails the check.
	down bool

	// mu guards the fields.
	mu sync.Mutex
}

// check records a provider and fails while down.
func (c *checks) check(_ context.Context, cfg *auth.Config) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.last = cfg

	if c.down {
		return errDown
	}

	return nil
}

// keyOf returns a seal key from text.
func keyOf(t *testing.T, text string) *seal.Key {
	t.Helper()

	key, err := seal.NewKey(secret.Secret(strings.Repeat(text, 32)))
	require.NoError(t, err)

	return key
}

// fixture is a service over a new store.
type fixture struct {
	service *Service
	store   *store.Store
	live    *auth.Live
	checks  *checks
}

// newFixture returns a service with a seal key over a new store.
func newFixture(t *testing.T) *fixture {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	fix := &fixture{store: database, live: auth.NewLive(), checks: &checks{}}
	fix.service = fix.with(seal.NewKeyring(keyOf(t, "a")))

	return fix
}

// with returns a service over the fixture's store with other seal keys.
func (f *fixture) with(keys *seal.Keyring) *Service {
	return New(Config{
		Store: f.store, Live: f.live, Secrets: nil, Log: discard{}, Keys: keys, Now: time.Now,
		Check: f.checks.check, PublicURL: "https://gpsu.example",
	})
}

// changeOf returns a valid change with a new secret.
func changeOf(issuer string) *Change {
	return &Change{
		Secret: clientSecret, Name: " Authentik ", Issuer: issuer, ClientID: "gpsu-web",
		CLI:   []Client{{Issuer: issuer, ClientID: "gpsu-cli"}},
		Roles: Roles{Admins: []string{"admins", " admins ", ""}, Operators: nil, Viewers: []string{"staff"}},
	}
}

// TestSave covers setting the provider. Sign-in uses it at once. The secret
// is encrypted. A change without a secret keeps it. Groups are trimmed and
// kept once.
func TestSave(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	current, err := fix.service.Current(t.Context())
	require.NoError(t, err)
	assert.False(t, current.Enabled)
	assert.Equal(t, "https://gpsu.example/auth/callback", current.RedirectURL)

	require.NoError(t, fix.service.Save(t.Context(), "local:nick", changeOf("https://auth.example/o/gpsu/")))
	assert.True(t, fix.live.Enabled())
	assert.Equal(t, "Authentik", fix.live.Name())
	assert.Equal(t, clientSecret, fix.checks.last.Web.Secret)

	stored, err := fix.store.Setting(t.Context(), settingName)
	require.NoError(t, err)
	assert.NotContains(t, stored, clientSecret.Reveal(), "the secret is encrypted")

	current, err = fix.service.Current(t.Context())
	require.NoError(t, err)
	assert.True(t, current.Enabled)
	assert.Equal(t, []string{"admins"}, current.Roles.Admins)
	assert.Equal(t, "Authentik", current.Name)

	kept := changeOf("https://auth.example/o/gpsu/")
	kept.Secret, kept.Name = "", "Company"

	require.NoError(t, fix.service.Save(t.Context(), "local:nick", kept))
	assert.Equal(t, clientSecret, fix.checks.last.Web.Secret, "the secret stays")
	assert.Equal(t, "Company", fix.live.Name())
}

// TestSaveRefuses covers providers that are not saved. Each says what to
// fix. A provider whose issuer does not answer is not saved either.
func TestSaveRefuses(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	for name, test := range map[string]struct {
		change func(*Change)
		want   string
	}{
		"issuer":     {func(c *Change) { c.Issuer = "auth.example" }, "the issuer must be an http or https URL"},
		"client ID":  {func(c *Change) { c.ClientID = " " }, "enter the client ID"},
		"no secret":  {func(c *Change) { c.Secret = "" }, "enter the client secret"},
		"both":       {func(c *Change) { c.SecretVault = &config.VaultSecret{Path: "p", Key: "k"} }, "not both"},
		"cli":        {func(c *Change) { c.CLI = []Client{{Issuer: "x", ClientID: "y"}} }, "issuer URL and a client ID"},
		"cli twice":  {func(c *Change) { c.CLI = append(c.CLI, c.CLI[0]) }, "listed twice"},
		"cli is web": {func(c *Change) { c.CLI = []Client{{Issuer: c.Issuer, ClientID: c.ClientID}} }, "its own client"},
		"vault": {func(c *Change) {
			c.Secret, c.SecretVault = "", &config.VaultSecret{Path: "p", Key: "k"}
		}, "Vault isn't set up"},
	} {
		change := changeOf("https://auth.example/")
		test.change(change)

		err := fix.service.Save(t.Context(), "local:nick", change)
		require.ErrorIs(t, err, ErrInvalid, name)
		assert.Contains(t, err.Error(), test.want, name)
	}

	err := fix.with(nil).Save(t.Context(), "local:nick", changeOf("https://auth.example/"))
	require.ErrorIs(t, err, ErrInvalid)
	assert.Contains(t, err.Error(), "needs a seal key")

	fix.checks.down = true

	require.ErrorIs(t, fix.service.Save(t.Context(), "local:nick", changeOf("https://auth.example/")), ErrCheck)
	assert.False(t, fix.live.Enabled(), "a provider that does not answer is not saved")

	_, err = fix.store.Setting(t.Context(), settingName)
	require.ErrorIs(t, err, store.ErrNotFound)
}

// TestNewIssuer covers changing the issuer. It needs confirming. It then
// signs out the provider's users. Local accounts stay signed in.
func TestNewIssuer(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	start := time.UnixMilli(1_000_000)

	_, _, err := fix.store.SeeUser(t.Context(), store.Sighting{
		Subject: "provider-user", Name: "", Email: "",
		GroupRole: "viewer",
	}, start)
	require.NoError(t, err)

	require.NoError(t, fix.service.Save(t.Context(), "local:nick", changeOf("https://auth.example/")))

	moved := changeOf("https://other.example/")
	require.ErrorIs(t, fix.service.Save(t.Context(), "local:nick", moved), ErrConfirm)
	assert.Equal(t, "https://auth.example/", fix.live.Issuer())

	moved.ConfirmIssuer = true
	require.NoError(t, fix.service.Save(t.Context(), "local:nick", moved))
	assert.Equal(t, "https://other.example/", fix.live.Issuer())

	user, _, err := fix.store.User(t.Context(), "provider-user")
	require.NoError(t, err)
	assert.True(t, user.NotBefore.After(start), "the provider's users are signed out")
}

// TestRemove covers removing the provider. Sign-in stops using it. Its users
// are signed out. A second removal finds none.
func TestRemove(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	require.ErrorIs(t, fix.service.Remove(t.Context(), "local:nick"), ErrNotSet)
	require.NoError(t, fix.service.Save(t.Context(), "local:nick", changeOf("https://auth.example/")))
	require.NoError(t, fix.service.Remove(t.Context(), "local:nick"))
	assert.False(t, fix.live.Enabled())

	events, err := fix.store.Events(t.Context(), 10)
	require.NoError(t, err)
	require.NotEmpty(t, events)
	assert.Equal(t, actionRemoved, events[0].Action)
}

// TestStart covers reading the provider at startup and after a restore. A
// rotated seal key encrypts the secret again. A provider deleted by a
// restore stops sign-in.
func TestStart(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	require.NoError(t, fix.service.Start(t.Context()))
	assert.False(t, fix.live.Enabled())

	require.NoError(t, fix.service.Save(t.Context(), "local:nick", changeOf("https://auth.example/")))

	rotated := fix.with(seal.NewKeyring(keyOf(t, "b"), keyOf(t, "a")))
	fix.live.Set(nil)
	require.NoError(t, rotated.Start(t.Context()))
	assert.True(t, fix.live.Enabled())

	only := fix.with(seal.NewKeyring(keyOf(t, "b")))
	require.NoError(t, only.Start(t.Context()), "the secret is encrypted with the new key")

	require.NoError(t, fix.store.DeleteSetting(t.Context(), settingName))
	only.Forget()
	assert.False(t, fix.live.Enabled())

	require.NoError(t, fix.store.PutSetting(t.Context(), settingName, "{", time.Now(), "x"))
	require.Error(t, only.Start(t.Context()))
}

// TestStartVault covers a secret named in Vault while Vault isn't set up. It is
// refused with what to fix.
func TestStartVault(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	withVault := New(Config{
		Store: fix.store, Live: fix.live, Secrets: noVault{}, Log: discard{}, Keys: nil, Now: time.Now,
		Check: fix.checks.check, PublicURL: "https://gpsu.example",
	})

	change := changeOf("https://auth.example/")
	change.Secret, change.SecretVault = "", &config.VaultSecret{Path: "gpsu/oidc", Key: "secret"}

	doc, err := withVault.next(change, nil, false)
	require.NoError(t, err)
	require.NoError(t, withVault.put(t.Context(), &doc, "local:nick"))

	err = fix.with(nil).Start(t.Context())
	require.ErrorIs(t, err, ErrInvalid)
	assert.Contains(t, err.Error(), "Vault isn't set up")
}
