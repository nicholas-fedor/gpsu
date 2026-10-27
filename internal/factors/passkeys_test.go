// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package factors

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/descope/virtualwebauthn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// site is where the passkey tests reach gpsu.
const site = "https://gpsu.example"

// relyingParty is gpsu as the virtual authenticator sees it.
var relyingParty = virtualwebauthn.RelyingParty{ID: "gpsu.example", Name: "gpsu", Origin: site}

// authenticator is a virtual authenticator holding an account's passkeys.
type authenticator struct {
	// device signs ceremonies.
	device virtualwebauthn.Authenticator

	// credentials are its passkeys in the order they were added.
	credentials []virtualwebauthn.Credential
}

// withSite returns the fixture's service at the test site.
//
// Parameters:
//   - t: the test.
//   - f: the fixture.
//   - keys: the seal keys.
//
// Returns:
//   - *Service: the service.
func withSite(t *testing.T, f *fixture, keys *seal.Keyring) *Service {
	t.Helper()

	public, err := url.Parse(site)
	require.NoError(t, err)

	return New(Config{
		Store: f.store, Codes: f.store, Passkeys: f.store, Audit: f.store, Keys: keys, Site: public, Log: quietLog{},
		Now: func() time.Time { return f.now },
	})
}

// register adds a passkey to the authenticator and to the account.
//
// Parameters:
//   - t: the test.
//   - service: the service.
//   - device: the authenticator.
//   - name: the passkey's name.
//
// Returns:
//   - []string: the recovery codes the passkey brought, or nil.
func (a *authenticator) register(t *testing.T, service *Service, name string) []string {
	t.Helper()

	ceremony, err := service.BeginPasskey(t.Context(), subject, "nick")
	require.NoError(t, err)

	options, err := virtualwebauthn.ParseAttestationOptions(string(ceremony.Options))
	require.NoError(t, err)

	for i := range a.credentials {
		assert.True(t, a.credentials[i].IsExcludedForAttestation(*options), "a passkey is added once")
	}

	a.device.Options.UserHandle = []byte(options.UserID)

	credential := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	response := virtualwebauthn.CreateAttestationResponse(relyingParty, a.device, credential, *options)

	codes, err := service.AddPasskey(t.Context(), subject, name, ceremony.Session, []byte(response))
	require.NoError(t, err)

	a.device.AddCredential(credential)
	a.credentials = append(a.credentials, credential)

	shown := make([]string, 0, len(codes))
	for _, code := range codes {
		shown = append(shown, code.Reveal())
	}

	return shown
}

// assert answers a sign-in ceremony with the authenticator's first allowed
// passkey. A sign-in that allows any passkey gets its first one.
//
// Parameters:
//   - t: the test.
//   - options: the ceremony's options.
//
// Returns:
//   - []byte: the response.
func (a *authenticator) assert(t *testing.T, options []byte) []byte {
	t.Helper()

	parsed, err := virtualwebauthn.ParseAssertionOptions(string(options))
	require.NoError(t, err)

	credential := a.device.FindAllowedCredential(*parsed)
	if len(parsed.AllowCredentials) == 0 {
		credential = &a.credentials[0]
	}

	require.NotNil(t, credential)

	return []byte(virtualwebauthn.CreateAssertionResponse(relyingParty, a.device, *credential, *parsed))
}

// TestPasskeysAvailable covers when gpsu can offer passkeys. They need a
// seal key and a public URL whose host is a name.
func TestPasskeysAvailable(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	assert.True(t, withSite(t, fix, seal.NewKeyring(keyOf(t, "a"))).PasskeysAvailable())
	assert.False(t, withSite(t, fix, nil).PasskeysAvailable())
	assert.False(t, fix.service.PasskeysAvailable(), "no public URL")

	for _, address := range []string{"http://127.0.0.1:8090", "http://[::1]:8090"} {
		public, err := url.Parse(address)
		require.NoError(t, err)

		service := New(Config{
			Store: fix.store, Codes: fix.store, Passkeys: fix.store, Audit: fix.store,
			Keys: seal.NewKeyring(keyOf(t, "a")), Site: public, Log: quietLog{}, Now: time.Now,
		})
		assert.False(t, service.PasskeysAvailable(), address)

		_, err = service.BeginPasskeySignIn()
		require.ErrorIs(t, err, ErrNoPasskeys)
	}
}

// TestPasskeyLifecycle covers a passkey from start to end. The first one
// brings recovery codes. A second keeps them. Either signs in alone or as
// the second step. A passkey from another account is refused as its second
// step. A rotated seal key encrypts each credential again. Removing the last
// passkey removes the codes.
func TestPasskeyLifecycle(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	service := withSite(t, fix, seal.NewKeyring(keyOf(t, "a")))
	device := &authenticator{device: virtualwebauthn.NewAuthenticator(), credentials: nil}

	codes := device.register(t, service, "Laptop")
	assert.Len(t, codes, 10)

	fix.now = fix.now.Add(time.Second)
	assert.Empty(t, device.register(t, service, " Phone "), "a second passkey keeps the codes")

	passkeys, err := service.Passkeys(t.Context(), subject)
	require.NoError(t, err)
	require.Len(t, passkeys, 2)
	assert.Equal(t, "Phone", passkeys[1].Name)

	status, err := service.Status(t.Context(), subject)
	require.NoError(t, err)
	assert.Equal(t, 2, status.Passkeys)
	assert.True(t, status.Enabled())

	fix.now = fix.now.Add(time.Minute)

	ceremony, err := service.BeginPasskeySignIn()
	require.NoError(t, err)

	signedIn, err := service.FinishPasskeySignIn(t.Context(), ceremony.Session, device.assert(t, ceremony.Options))
	require.NoError(t, err)
	assert.Equal(t, subject, signedIn)

	passkeys, err = service.Passkeys(t.Context(), subject)
	require.NoError(t, err)
	assert.Equal(t, fix.now, passkeys[0].LastUsed)

	require.NoError(t, service.Start(t.Context()))
	rotated := withSite(t, fix, seal.NewKeyring(keyOf(t, "b"), keyOf(t, "a")))
	require.NoError(t, rotated.Start(t.Context()))

	step, err := withSite(t, fix, seal.NewKeyring(keyOf(t, "b"))).BeginPasskeyStep(t.Context(), subject)
	require.NoError(t, err)
	require.NoError(t, withSite(t, fix, seal.NewKeyring(keyOf(t, "b"))).FinishPasskeyStep(
		t.Context(), subject, step.Session, device.assert(t, step.Options),
	), "the new key alone opens them")

	service = withSite(t, fix, seal.NewKeyring(keyOf(t, "b")))

	require.NoError(t, fix.store.CreateAccount(t.Context(), &store.NewAccount{
		Account: store.Account{Created: fix.now, Subject: "local:sam", Username: "sam", CreatedBy: "setup"},
		Link: store.SetupLink{
			Created: fix.now, Expires: fix.now.Add(time.Hour), Subject: "local:sam", SecretHash: []byte("y"),
		},
		Name: "Sam", Role: "viewer",
	}))

	_, err = service.BeginPasskeyStep(t.Context(), "local:sam")
	require.ErrorIs(t, err, ErrPasskey, "an account without a passkey has no step")

	step, err = service.BeginPasskeyStep(t.Context(), subject)
	require.NoError(t, err)

	err = service.FinishPasskeyStep(t.Context(), "local:sam", step.Session, device.assert(t, step.Options))
	require.ErrorIs(t, err, ErrPasskey, "another account's passkey is refused")

	require.NoError(t, service.RenamePasskey(t.Context(), subject, passkeys[0].ID, "Work laptop"))
	require.ErrorIs(t, service.RenamePasskey(t.Context(), subject, passkeys[0].ID, " "), ErrPasskeyName)

	require.NoError(t, service.RemovePasskey(t.Context(), subject, subject, passkeys[0].ID))
	require.NoError(t, service.RemovePasskey(t.Context(), subject, subject, passkeys[1].ID))

	status, err = service.Status(t.Context(), subject)
	require.NoError(t, err)
	assert.False(t, status.Enabled())
	assert.Zero(t, status.RecoveryCodes, "the codes go with the last passkey")

	assert.Equal(t, []string{
		"passkey-removed " + subject + " " + subject, "passkey-removed " + subject + " " + subject,
	}, fix.events(t, 2))
}

// TestPasskeyRefusals covers responses gpsu refuses. A name must be 1 to 64
// characters. A response or session that does not read is refused. A
// response to another ceremony is refused.
func TestPasskeyRefusals(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	service := withSite(t, fix, seal.NewKeyring(keyOf(t, "a")))

	_, err := service.AddPasskey(t.Context(), subject, strings.Repeat("x", 65), nil, nil)
	require.ErrorIs(t, err, ErrPasskeyName)

	_, err = service.AddPasskey(t.Context(), subject, "Laptop", []byte("{"), []byte("{}"))
	require.ErrorIs(t, err, ErrPasskey)

	ceremony, err := service.BeginPasskey(t.Context(), subject, "nick")
	require.NoError(t, err)

	_, err = service.AddPasskey(t.Context(), subject, "Laptop", ceremony.Session, []byte("{}"))
	require.ErrorIs(t, err, ErrPasskey)

	device := &authenticator{device: virtualwebauthn.NewAuthenticator(), credentials: nil}
	device.register(t, service, "Laptop")

	first, err := service.BeginPasskeySignIn()
	require.NoError(t, err)

	second, err := service.BeginPasskeySignIn()
	require.NoError(t, err)

	_, err = service.FinishPasskeySignIn(t.Context(), second.Session, device.assert(t, first.Options))
	require.ErrorIs(t, err, ErrPasskey, "a response answers only its own challenge")
}
