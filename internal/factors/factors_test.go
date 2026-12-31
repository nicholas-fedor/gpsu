// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package factors

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/totp"
)

// subject is the local account the tests add factors to.
const subject = "local:nick"

// fixture is a service over a new store with a seal key and a clock the
// test moves.
type fixture struct {
	// service is the service.
	service *Service

	// store is its store.
	store *store.Store

	// now is the clock.
	now time.Time
}

// quietLog drops what the service logs.
type quietLog struct{}

// Warn drops the message.
func (quietLog) Warn(context.Context, string, ...any) {}

// keyOf returns a seal key from a letter.
//
// Parameters:
//   - t: the test.
//   - letter: repeated to make the key.
//
// Returns:
//   - *seal.Key: the key.
func keyOf(t *testing.T, letter string) *seal.Key {
	t.Helper()

	key, err := seal.NewKey(secret.Secret(strings.Repeat(letter, 32)))
	require.NoError(t, err)

	return key
}

// newFixture returns a service whose store holds the account local:nick.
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

	created := time.Unix(1_800_000_000, 0)
	require.NoError(t, database.CreateAccount(t.Context(), &store.NewAccount{
		Account: store.Account{Created: created, Subject: subject, Username: "nick", CreatedBy: "setup"},
		Link:    store.SetupLink{Created: created, Expires: created.Add(time.Hour), Subject: subject, SecretHash: []byte("x")},
		Name:    "Nick", Role: "admin",
	}))

	fix := &fixture{store: database, now: created}
	fix.service = fix.with(seal.NewKeyring(keyOf(t, "a")))

	return fix
}

// with returns a service over the fixture's store with other seal keys.
//
// Parameters:
//   - keys: the seal keys, or nil.
//
// Returns:
//   - *Service: the service.
func (f *fixture) with(keys *seal.Keyring) *Service {
	return New(Config{
		Store: f.store, Codes: f.store, Passkeys: f.store, Audit: f.store, Keys: keys, Site: nil, Log: quietLog{},
		Now: func() time.Time { return f.now },
	})
}

// codeNow returns the app's code at the fixture's time.
//
// Parameters:
//   - t: the test.
//   - key: the app's secret.
//
// Returns:
//   - string: the code.
func (f *fixture) codeNow(t *testing.T, key secret.Secret) string {
	t.Helper()

	code, err := totp.Code(key, totp.StepOf(f.now))
	require.NoError(t, err)

	return code
}

// events returns the latest audit events, newest first, as "action actor
// detail".
//
// Parameters:
//   - t: the test.
//   - limit: how many.
//
// Returns:
//   - []string: the events.
func (f *fixture) events(t *testing.T, limit int) []string {
	t.Helper()

	events, err := f.store.Events(t.Context(), limit)
	require.NoError(t, err)

	lines := make([]string, 0, len(events))
	for _, event := range events {
		lines = append(lines, event.Action+" "+event.Actor+" "+event.Detail)
	}

	return lines
}

// enroll adds an app and returns its secret and recovery codes.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - secret.Secret: the app's secret.
//   - []secret.Secret: the recovery codes.
func (f *fixture) enroll(t *testing.T) (secret.Secret, []secret.Secret) {
	t.Helper()

	enrollment, err := f.service.Begin(t.Context(), subject, "nick")
	require.NoError(t, err)

	codes, err := f.service.Confirm(t.Context(), subject, f.codeNow(t, enrollment.Secret))
	require.NoError(t, err)

	return enrollment.Secret, codes
}

// TestEnroll covers adding an app. The key URI names gpsu and the account. A
// wrong code doesn't confirm it. A right one does and makes ten recovery
// codes. A second app is refused until the first is removed.
func TestEnroll(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	status, err := fix.service.Status(t.Context(), subject)
	require.NoError(t, err)
	assert.False(t, status.App)

	enrollment, err := fix.service.Begin(t.Context(), subject, "nick")
	require.NoError(t, err)

	uri, err := url.Parse(enrollment.URI.Reveal())
	require.NoError(t, err)
	assert.Equal(t, "/gpsu:nick", uri.Path)
	assert.Equal(t, enrollment.Secret.Reveal(), uri.Query().Get("secret"))

	_, err = fix.service.Confirm(t.Context(), subject, "000000")
	require.ErrorIs(t, err, ErrCode)

	status, err = fix.service.Status(t.Context(), subject)
	require.NoError(t, err)
	assert.False(t, status.App, "an app is added only once confirmed")

	codes, err := fix.service.Confirm(t.Context(), subject, fix.codeNow(t, enrollment.Secret))
	require.NoError(t, err)
	assert.Len(t, codes, 10)
	assert.Regexp(t, `^[A-Z2-7]{5}-[A-Z2-7]{5}$`, codes[0].Reveal())

	status, err = fix.service.Status(t.Context(), subject)
	require.NoError(t, err)
	assert.True(t, status.App)
	assert.Equal(t, 10, status.RecoveryCodes)
	assert.Equal(t, fix.now, status.Added)

	_, err = fix.service.Begin(t.Context(), subject, "nick")
	require.ErrorIs(t, err, ErrEnrolled)

	_, err = fix.service.Confirm(t.Context(), subject, fix.codeNow(t, enrollment.Secret))
	require.ErrorIs(t, err, ErrNotPending)

	require.NoError(t, fix.service.Remove(t.Context(), "local:admin", subject))

	_, err = fix.service.Begin(t.Context(), subject, "nick")
	require.NoError(t, err, "a removed app can be added again")

	assert.Equal(t, []string{
		"second-factors-removed local:admin " + subject, "authenticator-app-added " + subject + " " + subject,
	}, fix.events(t, 2))
}

// TestRemoveOwner covers removing the owner's second factors. Another admin
// is refused. The owner's app, passkey, and recovery codes stay, and the audit
// log records nothing. The owner may remove them.
func TestRemoveOwner(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	require.NoError(t, fix.store.ChangePassword(t.Context(), subject, "hash", fix.now, ""))
	require.NoError(t, fix.store.ClaimOwner(t.Context(), subject, fix.now))
	fix.enroll(t)
	require.NoError(t, fix.store.AddPasskey(t.Context(), &store.Passkey{
		Created: fix.now, LastUsed: time.Time{}, Subject: subject, Name: "Laptop", KeyID: "a", ID: []byte("id"),
		SealedCredential: []byte("sealed"),
	}, nil))

	before, err := fix.service.Status(t.Context(), subject)
	require.NoError(t, err)
	require.True(t, before.App)
	require.Equal(t, 1, before.Passkeys)
	require.Equal(t, 10, before.RecoveryCodes)

	events := fix.events(t, 10)

	require.ErrorIs(t, fix.service.Remove(t.Context(), "local:admin", subject), store.ErrOwnerProtected)

	after, err := fix.service.Status(t.Context(), subject)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	assert.Equal(t, events, fix.events(t, 10))

	require.NoError(t, fix.service.Remove(t.Context(), subject, subject))

	after, err = fix.service.Status(t.Context(), subject)
	require.NoError(t, err)
	assert.False(t, after.Enabled())
	assert.Zero(t, after.RecoveryCodes)
}

// TestBeginReuses covers a secret that waits. Begin returns it for 10
// minutes. A reload then keeps the app the user scanned. After that, Begin
// makes a new one.
func TestBeginReuses(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	first, err := fix.service.Begin(t.Context(), subject, "nick")
	require.NoError(t, err)

	fix.now = fix.now.Add(9 * time.Minute)

	again, err := fix.service.Begin(t.Context(), subject, "nick")
	require.NoError(t, err)
	assert.Equal(t, first.Secret, again.Secret)
	assert.Equal(t, first.URI, again.URI)

	fix.now = fix.now.Add(time.Minute)

	fresh, err := fix.service.Begin(t.Context(), subject, "nick")
	require.NoError(t, err)
	assert.NotEqual(t, first.Secret, fresh.Secret)
}

// TestAvailable covers whether accounts can add an app. That needs a seal
// key.
func TestAvailable(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	assert.True(t, fix.service.Available())
	assert.False(t, fix.with(nil).Available())
}

// TestVerify covers signing in with a second factor. A code from the app
// works once. The next step's code works. A recovery code works once in any
// case and with or without its dash. A wrong code is refused.
func TestVerify(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	key, codes := fix.enroll(t)

	fix.now = fix.now.Add(totp.Step)
	current := fix.codeNow(t, key)

	used, err := fix.service.Verify(t.Context(), subject, current)
	require.NoError(t, err)
	assert.Equal(t, UsedApp, used)

	_, err = fix.service.Verify(t.Context(), subject, current)
	require.ErrorIs(t, err, ErrCode, "a code works once")

	fix.now = fix.now.Add(totp.Step)

	_, err = fix.service.Verify(t.Context(), subject, fix.codeNow(t, key))
	require.NoError(t, err)

	typed := strings.ToLower(strings.ReplaceAll(codes[3].Reveal(), "-", " "))

	used, err = fix.service.Verify(t.Context(), subject, typed)
	require.NoError(t, err)
	assert.Equal(t, UsedRecoveryCode, used)

	_, err = fix.service.Verify(t.Context(), subject, codes[3].Reveal())
	require.ErrorIs(t, err, ErrCode, "a recovery code works once")
	assert.Equal(t, []string{"recovery-code-used " + subject + " " + subject}, fix.events(t, 1))

	_, err = fix.service.Verify(t.Context(), subject, "123456")
	require.ErrorIs(t, err, ErrCode)

	status, err := fix.service.Status(t.Context(), subject)
	require.NoError(t, err)
	assert.Equal(t, 9, status.RecoveryCodes)
	assert.Equal(t, fix.now, status.LastUsed)
}

// TestNewRecoveryCodes covers replacing the recovery codes. The old ones stop
// working. An account without an app gets none.
func TestNewRecoveryCodes(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	_, err := fix.service.NewRecoveryCodes(t.Context(), subject)
	require.ErrorIs(t, err, ErrNoFactor)

	_, old := fix.enroll(t)

	fresh, err := fix.service.NewRecoveryCodes(t.Context(), subject)
	require.NoError(t, err)
	assert.Len(t, fresh, 10)
	assert.Equal(t, []string{"recovery-codes-made " + subject + " " + subject}, fix.events(t, 1))

	_, err = fix.service.Verify(t.Context(), subject, old[0].Reveal())
	require.ErrorIs(t, err, ErrCode)

	_, err = fix.service.Verify(t.Context(), subject, fresh[0].Reveal())
	require.NoError(t, err)
}

// TestSealKeys covers the seal key. Without one, no app can be added. A
// rotated key encrypts each secret again at startup. The old key is then no
// longer needed.
func TestSealKeys(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	_, err := fix.with(nil).Begin(t.Context(), subject, "nick")
	require.ErrorIs(t, err, ErrNoKey)

	key, _ := fix.enroll(t)

	require.NoError(t, fix.with(seal.NewKeyring(keyOf(t, "b"), keyOf(t, "a"))).Start(t.Context()))

	fix.service = fix.with(seal.NewKeyring(keyOf(t, "b")))
	fix.now = fix.now.Add(totp.Step)

	_, err = fix.service.Verify(t.Context(), subject, fix.codeNow(t, key))
	require.NoError(t, err, "the secret is encrypted with the new key")

	require.Error(t, fix.with(seal.NewKeyring(keyOf(t, "c"))).Start(t.Context()),
		"a secret no key opens stops the start")
}

// TestRemoveApp covers removing only the app. Its codes go with it when no
// passkey stays.
func TestRemoveApp(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.enroll(t)

	require.NoError(t, fix.service.RemoveApp(t.Context(), subject, subject))

	status, err := fix.service.Status(t.Context(), subject)
	require.NoError(t, err)
	assert.False(t, status.Enabled())
	assert.Zero(t, status.RecoveryCodes)
	assert.Equal(t, []string{"authenticator-app-removed " + subject + " " + subject}, fix.events(t, 1))

	_, err = fix.service.NewRecoveryCodes(t.Context(), subject)
	require.ErrorIs(t, err, ErrNoFactor)
}
