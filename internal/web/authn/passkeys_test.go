// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/descope/virtualwebauthn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// relyingParty is gpsu as the virtual authenticator sees it.
var relyingParty = virtualwebauthn.RelyingParty{ID: "gpsu.example", Name: "gpsu", Origin: siteURL}

// device is a virtual authenticator with one passkey.
type device struct {
	// authenticator signs ceremonies.
	authenticator virtualwebauthn.Authenticator

	// credential is its passkey.
	credential virtualwebauthn.Credential
}

// ceremony starts a passkey ceremony with a page's CSRF token. It returns the
// options the browser gets.
//
// Parameters:
//   - t: the test.
//   - page: the page whose form starts it.
//   - path: the ceremony's begin path.
//
// Returns:
//   - string: the options.
func (f *fixture) ceremony(t *testing.T, page, path string) string {
	t.Helper()

	match := tokenField.FindStringSubmatch(page)
	require.Len(t, match, 2, "the page carries a CSRF token")

	started, options := f.do(t, http.MethodPost, path, http.Header{"Origin": {siteURL}, csrfHeader: {match[1]}}, nil)
	require.Equal(t, http.StatusOK, started.StatusCode, options)
	assert.Equal(t, "no-store", started.Header.Get("Cache-Control"))

	return options
}

// register makes a passkey from a registration's options.
//
// Parameters:
//   - t: the test.
//   - options: the registration's options.
//
// Returns:
//   - *device: the authenticator with the passkey.
//   - string: the browser's answer.
func register(t *testing.T, options string) (*device, string) {
	t.Helper()

	parsed, err := virtualwebauthn.ParseAttestationOptions(options)
	require.NoError(t, err)

	made := &device{
		authenticator: virtualwebauthn.NewAuthenticator(),
		credential:    virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2),
	}
	made.authenticator.Options.UserHandle = []byte(parsed.UserID)

	answer := virtualwebauthn.CreateAttestationResponse(relyingParty, made.authenticator, made.credential, *parsed)
	made.authenticator.AddCredential(made.credential)

	return made, answer
}

// assert answers a sign-in's options with the device's passkey.
//
// Parameters:
//   - t: the test.
//   - options: the sign-in's options.
//
// Returns:
//   - string: the browser's answer.
func (d *device) assert(t *testing.T, options string) string {
	t.Helper()

	parsed, err := virtualwebauthn.ParseAssertionOptions(options)
	require.NoError(t, err)

	return virtualwebauthn.CreateAssertionResponse(relyingParty, d.authenticator, d.credential, *parsed)
}

// TestPasskeyAtSetup covers an admin without a second factor. The setup page
// offers a passkey instead of an app. The first passkey brings recovery
// codes. The sign-in then finishes.
func TestPasskeyAtSetup(t *testing.T) {
	t.Parallel()

	fix := newFactorFixture(t)

	_, _ = fix.passwordSignIn(t, "admin", adminPassword, "/audit")
	_, page := fix.do(t, http.MethodGet, "/auth/second-factor", nil, nil)
	assert.Contains(t, page, "<title>Add a second factor · gpsu</title>")
	assert.Contains(t, page, `data-passkey-begin="/auth/second-factor/passkey/begin"`)

	_, answer := register(t, fix.ceremony(t, page, "/auth/second-factor/passkey/begin"))

	refused, again := fix.submit(t, page, "/auth/second-factor/passkey", url.Values{"name": {""}, "response": {answer}})
	assert.Equal(t, http.StatusBadRequest, refused.StatusCode)
	assert.Contains(t, again, passkeyBadName)

	_, answer = register(t, fix.ceremony(t, again, "/auth/second-factor/passkey/begin"))

	added, saved := fix.submit(t, again, "/auth/second-factor/passkey", url.Values{
		"name": {"Laptop"}, "response": {answer},
	})
	require.Equal(t, http.StatusOK, added.StatusCode)
	assert.Len(t, recoveryCode.FindAllStringSubmatch(saved, -1), 10)

	done, _ := fix.submit(t, saved, "/auth/second-factor/done", url.Values{})
	assert.Equal(t, "/audit", done.Header.Get("Location"))

	status, _ := fix.me(t, nil)
	assert.Equal(t, http.StatusOK, status)
}

// TestPasskeySignIn covers a passkey alone and a passkey after the password.
// Alone, it signs in from the sign-in page. After the password, the code
// page offers it. Each ceremony answers once. A refused passkey draws the
// page again.
func TestPasskeySignIn(t *testing.T) {
	t.Parallel()

	fix := newFactorFixture(t)

	_, _ = fix.passwordSignIn(t, "admin", adminPassword, "/")
	_, page := fix.do(t, http.MethodGet, "/auth/second-factor", nil, nil)
	made, answer := register(t, fix.ceremony(t, page, "/auth/second-factor/passkey/begin"))
	_, saved := fix.submit(t, page, "/auth/second-factor/passkey", url.Values{"name": {"Laptop"}, "response": {answer}})
	_, _ = fix.submit(t, saved, "/auth/second-factor/done", url.Values{})

	fix.cookies = map[string]string{}

	_, login := fix.do(t, http.MethodGet, "/auth/login?next=%2Faudit", nil, nil)
	assert.Contains(t, login, "Sign in with a passkey")

	options := fix.ceremony(t, login, "/auth/passkey/begin")

	signed, _ := fix.submit(t, login, "/auth/passkey", url.Values{"next": {"/audit"}, "response": {made.assert(t, options)}})
	require.Equal(t, http.StatusSeeOther, signed.StatusCode)
	assert.Equal(t, "/audit", signed.Header.Get("Location"))

	status, caller := fix.me(t, nil)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "local:admin", caller.Subject)

	fix.cookies = map[string]string{}
	_, login = fix.do(t, http.MethodGet, "/auth/login", nil, nil)

	refused, body := fix.submit(t, login, "/auth/passkey", url.Values{"response": {made.assert(t, options)}})
	assert.Equal(t, http.StatusUnauthorized, refused.StatusCode, "a ceremony answers once")
	assert.Contains(t, body, "Your passkey didn&#39;t sign you in.")

	_, _ = fix.passwordSignIn(t, "admin", adminPassword, "/")
	_, code := fix.do(t, http.MethodGet, "/auth/verify", nil, nil)
	assert.Contains(t, code, "Use your passkey to finish signing in as admin.")
	assert.Contains(t, code, "Use a passkey")

	step, _ := fix.submit(t, code, "/auth/verify/passkey", url.Values{
		"response": {made.assert(t, fix.ceremony(t, code, "/auth/verify/passkey/begin"))},
	})
	assert.Equal(t, http.StatusSeeOther, step.StatusCode)

	status, _ = fix.me(t, nil)
	assert.Equal(t, http.StatusOK, status)
}
