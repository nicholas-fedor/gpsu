// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package provider

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/provider"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// errGone is input that ended.
var errGone = errors.New("input ended")

// typed hands out one secret as if the user typed it.
type typed struct {
	// labels are the prompts' labels in order.
	labels []string

	// value is the secret, or "" to fail.
	value secret.Secret
}

// ReadAs returns the secret.
//
// Parameters:
//   - label: what it asks for.
//
// Returns:
//   - secret.Secret: the secret.
//   - error: errGone without one.
func (p *typed) ReadAs(label string) (secret.Secret, error) {
	p.labels = append(p.labels, label)

	if p.value == "" {
		return "", errGone
	}

	return p.value, nil
}

// fakeAPI serves the provider's routes. It keeps the last change.
type fakeAPI struct {
	// current is the provider it serves.
	current rest.ProviderSettings

	// last is the last change sent.
	last *rest.ProviderChange

	// deleted counts removals.
	deleted int

	// mu guards the fields.
	mu sync.Mutex
}

// ServeHTTP answers a request.
//
// Parameters:
//   - writer: the response.
//   - request: the request.
func (f *fakeAPI) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if request.URL.Path != "/api/v1/provider" {
		writer.WriteHeader(http.StatusNotFound)

		return
	}

	switch request.Method {
	case http.MethodPut:
		body, _ := io.ReadAll(request.Body)

		var change rest.ProviderChange

		_ = json.Unmarshal(body, &change)
		f.last = &change
		f.current = rest.ProviderSettings{
			Name: change.Name, Issuer: change.Issuer, ClientID: change.ClientID, ClientSecret: rest.SecretEncrypted,
			CLI: change.CLI, Roles: change.Roles, Enabled: true, RedirectURL: f.current.RedirectURL,
		}
	case http.MethodDelete:
		f.deleted++
		f.current = rest.ProviderSettings{RedirectURL: f.current.RedirectURL}
	default:
	}

	err := json.NewEncoder(writer).Encode(f.current)
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
	}
}

// serve returns the service and the config of a fake API.
//
// Parameters:
//   - t: the test.
//   - api: the fake API.
//   - secrets: reads the client secret.
//
// Returns:
//   - *Service: the service.
//   - client.Config: the config.
func serve(t *testing.T, api *fakeAPI, secrets Secrets) (*Service, client.Config) {
	t.Helper()

	server := httptest.NewServer(api)
	t.Cleanup(server.Close)

	base, err := url.Parse(server.URL)
	require.NoError(t, err)

	return New(server.Client(), secrets), client.Config{Server: base, Tokens: client.Static("gpsu_secret")}
}

// TestSet covers setting the provider. A first provider asks for its secret.
// A later change keeps the secret and everything the edits leave out.
// --client-secret asks for a new one. A key in Vault needs none.
func TestSet(t *testing.T) {
	t.Parallel()

	api := &fakeAPI{current: rest.ProviderSettings{RedirectURL: "https://gpsu.example/auth/callback"}}
	secrets := &typed{value: "web-secret"}
	service, cfg := serve(t, api, secrets)

	issuer, clientID, admins := "https://auth.example/", "gpsu-web", []string{"admins"}

	saved, err := service.Set(t.Context(), cfg, &Edits{Issuer: &issuer, ClientID: &clientID, Admins: &admins})
	require.NoError(t, err)
	assert.True(t, saved.Enabled)
	assert.Equal(t, "web-secret", api.last.ClientSecret)
	assert.Equal(t, []string{"Client secret"}, secrets.labels)

	name := "Authentik"

	_, err = service.Set(t.Context(), cfg, &Edits{Name: &name})
	require.NoError(t, err)
	assert.Empty(t, api.last.ClientSecret, "the secret stays")
	assert.Equal(t, "https://auth.example/", api.last.Issuer)
	assert.Equal(t, []string{"admins"}, api.last.Roles.Admins)
	assert.Len(t, secrets.labels, 1)

	cli := []provider.Client{{Issuer: issuer, ClientID: "gpsu-cli"}}

	_, err = service.Set(t.Context(), cfg, &Edits{NewSecret: true, CLI: &cli, ConfirmIssuer: true})
	require.NoError(t, err)
	assert.Equal(t, "web-secret", api.last.ClientSecret)
	assert.Equal(t, cli, api.last.CLI)
	assert.True(t, api.last.ConfirmIssuer)

	vault := &config.VaultSecret{Path: "gpsu/oidc", Key: "secret"}

	_, err = service.Set(t.Context(), cfg, &Edits{SecretVault: vault, NewSecret: true})
	require.ErrorIs(t, err, errSecretSources)

	_, err = service.Set(t.Context(), cfg, &Edits{SecretVault: vault})
	require.NoError(t, err)
	assert.Equal(t, vault, api.last.ClientSecretVault)
}

// TestSetSecretFails covers a first provider whose secret cannot be read.
// Nothing is sent.
func TestSetSecretFails(t *testing.T) {
	t.Parallel()

	api := &fakeAPI{}
	service, cfg := serve(t, api, &typed{})

	_, err := service.Set(t.Context(), cfg, &Edits{})
	require.ErrorIs(t, err, errGone)
	assert.Nil(t, api.last)
}

// TestShowAndRemove covers reading and removing the provider.
func TestShowAndRemove(t *testing.T) {
	t.Parallel()

	api := &fakeAPI{current: rest.ProviderSettings{Issuer: "https://auth.example/", Enabled: true}}
	service, cfg := serve(t, api, &typed{})

	shown, err := service.Show(t.Context(), cfg)
	require.NoError(t, err)
	assert.Equal(t, "https://auth.example/", shown.Issuer)

	require.NoError(t, service.Remove(t.Context(), cfg))
	assert.Equal(t, 1, api.deleted)

	cfg.Server.Path = "/missing"

	_, err = service.Show(t.Context(), cfg)
	require.Error(t, err)
	require.Error(t, service.Remove(t.Context(), cfg))
}
