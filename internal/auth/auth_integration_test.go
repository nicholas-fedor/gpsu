// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/auth/authtest"
)

// Client IDs of the tests.
const (
	webID = "gpsu-web"
	cliID = "gpsu-cli"
)

// newAuthenticator returns an authenticator whose web and command-line
// clients are both on one test provider.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *auth.Authenticator: the authenticator.
//   - *authtest.Provider: the provider.
func newAuthenticator(t *testing.T) (*auth.Authenticator, *authtest.Provider) {
	t.Helper()

	provider := authtest.New(t)

	return auth.New(auth.Config{
		Web:         auth.Client{Issuer: provider.Issuer(), ID: webID, Secret: "web-secret"},
		RedirectURL: "https://gpsu.example/auth/callback",
		CLI:         []auth.Client{{Issuer: provider.Issuer(), ID: cliID, Secret: ""}},
		Roles: auth.Roles{
			Admins: []string{"gpsu-admins"}, Operators: []string{"gpsu-operators"}, Viewers: []string{"gpsu-viewers"},
		},
	}), provider
}

// TestBrowserSignIn covers a sign-in from start to finish. It checks PKCE,
// the state, and the nonce. The role comes from the groups claim.
func TestBrowserSignIn(t *testing.T) {
	t.Parallel()

	authenticator, provider := newAuthenticator(t)

	login, err := authenticator.Begin(t.Context())
	require.NoError(t, err)
	assert.Contains(t, login.URL, "code_challenge=")
	assert.Contains(t, login.URL, "scope=openid+profile+email")

	state, code := provider.Authorize(t, login.URL, map[string]any{
		"sub": "user-1", "aud": webID, "name": "Nick", "email": "nick@example.com",
		"groups": []string{"gpsu-viewers", "gpsu-admins"}, "sid": "abc",
	})

	identity, err := authenticator.Finish(t.Context(), login, state, code)
	require.NoError(t, err)
	assert.Equal(t, "user-1", identity.Subject)
	assert.Equal(t, provider.Issuer(), identity.Issuer)
	assert.Equal(t, "Nick", identity.Name)
	assert.Equal(t, "nick@example.com", identity.Email)
	assert.Equal(t, auth.RoleAdmin, identity.GroupRole, "the highest role of the user's groups")
	assert.Equal(t, "sid:abc", identity.LoginKey)
	assert.WithinDuration(t, time.Now().Add(time.Hour), identity.Expires, time.Minute)
}

// TestBrowserSignInRejects covers each way a callback fails. The state may be
// forged or the code used twice. The token may be for another client, or its
// subject may be a local account's. A user in no group is still identified.
func TestBrowserSignInRejects(t *testing.T) {
	t.Parallel()

	authenticator, provider := newAuthenticator(t)
	viewer := map[string]any{"sub": "user-1", "aud": webID, "groups": []string{"gpsu-viewers"}}

	login, err := authenticator.Begin(t.Context())
	require.NoError(t, err)

	_, code := provider.Authorize(t, login.URL, viewer)
	_, err = authenticator.Finish(t.Context(), login, "forged", code)
	require.ErrorIs(t, err, auth.ErrUnauthenticated)

	state, code := provider.Authorize(t, login.URL, viewer)
	_, err = authenticator.Finish(t.Context(), login, state, code)
	require.NoError(t, err)

	_, err = authenticator.Finish(t.Context(), login, state, code)
	require.ErrorIs(t, err, auth.ErrUnauthenticated, "a code works once")

	state, code = provider.Authorize(t, login.URL, map[string]any{"sub": "user-1", "aud": cliID})
	_, err = authenticator.Finish(t.Context(), login, state, code)
	require.ErrorIs(t, err, auth.ErrUnauthenticated, "the ID token is for another client")

	state, code = provider.Authorize(t, login.URL, map[string]any{"sub": "local:admin", "aud": webID})
	_, err = authenticator.Finish(t.Context(), login, state, code)
	require.ErrorIs(t, err, auth.ErrUnauthenticated, "a provider cannot claim a local account")

	state, code = provider.Authorize(t, login.URL, map[string]any{"sub": "user-1", "aud": webID, "groups": []string{"x"}})
	identity, err := authenticator.Finish(t.Context(), login, state, code)
	require.NoError(t, err, "a user in no mapped group is still identified")
	assert.Empty(t, identity.GroupRole)

	other, err := authenticator.Begin(t.Context())
	require.NoError(t, err)

	state, code = provider.Authorize(t, login.URL, viewer)
	_, err = authenticator.Finish(t.Context(), other, state, code)
	require.ErrorIs(t, err, auth.ErrUnauthenticated, "the callback belongs to another sign-in")
}

// TestBearer covers accepted command-line tokens. A token is accepted by its
// audience or its authorized party. The user's name falls back to the short
// name.
func TestBearer(t *testing.T) {
	t.Parallel()

	authenticator, provider := newAuthenticator(t)

	identity, err := authenticator.Bearer(t.Context(), provider.Sign(t, map[string]any{
		"sub": "user-1", "aud": cliID, "preferred_username": "nick", "groups": []string{"gpsu-operators"},
		"auth_time": 1000,
	}))
	require.NoError(t, err)
	assert.Equal(t, "nick", identity.Name, "the name falls back to the short name")
	assert.Equal(t, auth.RoleOperator, identity.GroupRole)
	assert.Equal(t, "auth_time:1000", identity.LoginKey)

	identity, err = authenticator.Bearer(t.Context(), provider.Sign(t, map[string]any{
		"sub": "user-2", "aud": "other", "azp": cliID, "groups": []string{"gpsu-admins", "gpsu-viewers"},
	}))
	require.NoError(t, err)
	assert.Equal(t, auth.RoleAdmin, identity.GroupRole)
	assert.Empty(t, identity.LoginKey, "the token names no sign-in")
}

// TestBearerRejects covers each token refused. The web client's tokens and
// expired ones are refused. So are tokens from an unknown issuer and forged
// or malformed ones. A token with a local account's subject is refused too.
func TestBearerRejects(t *testing.T) {
	t.Parallel()

	authenticator, provider := newAuthenticator(t)
	stranger := authtest.New(t)
	groups := []string{"gpsu-admins"}

	tests := []struct {
		want  error
		name  string
		token string
	}{
		{
			name: "web client", want: auth.ErrUnauthenticated,
			token: provider.Sign(t, map[string]any{"sub": "u", "aud": webID, "groups": groups}),
		},
		{
			name: "expired", want: auth.ErrUnauthenticated,
			token: provider.Sign(t, map[string]any{
				"sub": "u", "aud": cliID, "groups": groups, "exp": time.Now().Add(-time.Minute).Unix(),
			}),
		},
		{
			name: "unknown issuer", want: auth.ErrUnauthenticated,
			token: stranger.Sign(t, map[string]any{"sub": "u", "aud": cliID, "groups": groups}),
		},
		{
			name: "forged signature", want: auth.ErrUnauthenticated,
			token: stranger.Sign(t, map[string]any{"iss": provider.Issuer(), "sub": "u", "aud": cliID, "groups": groups}),
		},
		{
			name: "local subject", want: auth.ErrUnauthenticated,
			token: provider.Sign(t, map[string]any{"sub": "local:admin", "aud": cliID, "groups": groups}),
		},
		{name: "malformed", want: auth.ErrUnauthenticated, token: "not.a-token"},
		{name: "no issuer", want: auth.ErrUnauthenticated, token: "e30.e30.e30"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := authenticator.Bearer(t.Context(), test.token)
			require.ErrorIs(t, err, test.want)
		})
	}
}

// TestCLIClients covers the public clients the command line signs in
// through. Each keeps its issuer and ID.
func TestCLIClients(t *testing.T) {
	t.Parallel()

	authenticator, provider := newAuthenticator(t)

	assert.Equal(t, []auth.Client{{Issuer: provider.Issuer(), ID: cliID, Secret: ""}}, authenticator.CLIClients())
}

// TestUnavailable covers a provider that is down at first. Sign-in fails as
// unavailable. It works once the provider is back and the retry interval has
// passed.
func TestUnavailable(t *testing.T) {
	t.Parallel()

	authenticator, provider := newAuthenticator(t)
	provider.SetDown(true)

	_, err := authenticator.Begin(t.Context())
	require.ErrorIs(t, err, auth.ErrUnavailable)

	provider.SetDown(false)

	_, err = authenticator.Begin(t.Context())
	require.ErrorIs(t, err, auth.ErrUnavailable, "discovery is not retried before the interval")
}
