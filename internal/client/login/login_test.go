// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package login

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/auth/authtest"
	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authn"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// gpsuHost is the fake gpsu server's host.
const gpsuHost = "gpsu.example"

// cliID is the command line's client ID.
const cliID = "gpsu-cli"

// router sends requests for gpsu.example to a fake gpsu server. It sends
// every other request to the provider. Neither uses a socket. A sign-in can
// therefore run under [testing/synctest].
type router struct {
	// gpsu answers for the gpsu server.
	gpsu http.Handler

	// provider reaches the identity provider.
	provider http.RoundTripper
}

// fixture is a sign-in to a fake gpsu server through a fake provider.
type fixture struct {
	// service signs in.
	service *Service

	// provider is the identity provider.
	provider *authtest.Provider

	// store keeps the sign-in.
	store *credentials.Store

	// server is the gpsu server's URL.
	server *url.URL
}

// RoundTrip routes a request by its host.
//
// Parameters:
//   - request: the request.
//
// Returns:
//   - *http.Response: the response.
//   - error: the provider's error.
func (r router) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Host != gpsuHost {
		return r.provider.RoundTrip(request)
	}

	recorder := httptest.NewRecorder()
	r.gpsu.ServeHTTP(recorder, request)

	return recorder.Result(), nil
}

// newFixture returns a sign-in whose gpsu server names clients. It accepts
// any signed token as the admin nick.
//
// Parameters:
//   - t: the test.
//   - clients: the clients the gpsu server names.
//
// Returns:
//   - *fixture: the fixture.
func newFixture(t *testing.T, provider *authtest.Provider, clients []authn.CLIClient) *fixture {
	t.Helper()

	gpsu := http.NewServeMux()
	gpsu.HandleFunc("GET /auth/cli", func(writer http.ResponseWriter, _ *http.Request) {
		assert.NoError(t, json.NewEncoder(writer).Encode(authn.CLI{Clients: clients}))
	})
	gpsu.HandleFunc("GET /api/v1/me", func(writer http.ResponseWriter, request *http.Request) {
		if !strings.HasPrefix(request.Header.Get("Authorization"), "Bearer ey") {
			writer.WriteHeader(http.StatusUnauthorized)

			return
		}

		assert.NoError(t, json.NewEncoder(writer).Encode(rest.Me{User: users.User{Name: "Nick", Role: auth.RoleAdmin}}))
	})

	store := credentials.NewStore(filepath.Join(t.TempDir(), "credentials.json"))
	httpClient := &http.Client{Transport: router{gpsu: gpsu, provider: provider.Client().Transport}}

	return &fixture{
		service: New(store, httpClient), provider: provider, store: store,
		server: &url.URL{Scheme: "https", Host: gpsuHost},
	}
}

// TestLogin covers a device sign-in end to end. The user is told what to
// open and enter. The sign-in waits until they approve. gpsu accepts the
// tokens. They are kept with how to refresh them.
func TestLogin(t *testing.T) {
	t.Parallel()

	provider := authtest.New(t)

	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, provider, []authn.CLIClient{{Issuer: provider.Issuer(), ClientID: cliID}})

		var prompt bytes.Buffer

		type result struct {
			session Session
			err     error
		}

		done := make(chan result, 1)

		go func() {
			session, err := f.service.Login(t.Context(), f.server, &prompt)
			done <- result{session: session, err: err}
		}()

		synctest.Wait()
		assert.Contains(t, prompt.String(), "Open "+provider.Issuer()+"/activate?code=")
		assert.Contains(t, prompt.String(), "Waiting for you to approve it.")

		provider.ApproveDevices(map[string]any{"sub": "nick", "aud": cliID})

		got := <-done
		require.NoError(t, got.err)
		assert.Equal(t, Session{Server: "https://gpsu.example", Name: "Nick", Role: auth.RoleAdmin}, got.session)

		kept, err := f.store.Load()
		require.NoError(t, err)
		assert.Equal(t, "https://gpsu.example", kept.Server)
		assert.Equal(t, provider.Issuer()+"/token", kept.TokenURL)
		assert.Equal(t, cliID, kept.ClientID)
		assert.NotEmpty(t, kept.RefreshToken)
		assert.True(t, kept.Expiry.After(time.Now()))
	})
}

// TestLoginRefused covers sign-ins that cannot happen. A gpsu server
// without a command-line client says so. So does a provider that is down.
// Nothing is kept.
func TestLoginRefused(t *testing.T) {
	t.Parallel()

	provider := authtest.New(t)

	synctest.Test(t, func(t *testing.T) {
		none := newFixture(t, provider, nil)

		_, err := none.service.Login(t.Context(), none.server, &bytes.Buffer{})
		require.ErrorIs(t, err, ErrNoSignIn)

		elsewhere := newFixture(t, provider, []authn.CLIClient{{Issuer: "https://other.example", ClientID: cliID}})

		_, err = elsewhere.service.Login(t.Context(), elsewhere.server, &bytes.Buffer{})
		require.Error(t, err)

		_, err = elsewhere.store.Load()
		require.ErrorIs(t, err, credentials.ErrSignedOut)
	})
}

// TestLoginNotApproved covers a sign-in the user never approves. It ends
// when the device code expires. Nothing is kept.
func TestLoginNotApproved(t *testing.T) {
	t.Parallel()

	provider := authtest.New(t)

	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, provider, []authn.CLIClient{{Issuer: provider.Issuer(), ClientID: cliID}})

		_, err := f.service.Login(t.Context(), f.server, &bytes.Buffer{})
		require.ErrorContains(t, err, "the sign-in was not approved")

		_, err = f.store.Load()
		require.ErrorIs(t, err, credentials.ErrSignedOut)
	})
}

// TestLogout covers forgetting the sign-in. It names the server signed out
// of. Without a sign-in, there is nothing to forget.
func TestLogout(t *testing.T) {
	t.Parallel()

	store := credentials.NewStore(filepath.Join(t.TempDir(), "credentials.json"))
	require.NoError(t, store.Save(&credentials.Credentials{Server: "https://gpsu.example"}))

	service := New(store, nil)

	server, err := service.Logout()
	require.NoError(t, err)
	assert.Equal(t, "https://gpsu.example", server)

	server, err = service.Logout()
	require.NoError(t, err)
	assert.Empty(t, server)
}
