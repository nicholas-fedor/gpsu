// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// kvServer serves KV version 2 reads of fixed secrets to the token
// "agent-token". Each secret holds one key, "value".
//
// Parameters:
//   - t: the test.
//   - secrets: each secret's value by its path under /v1/secret/data/.
//
// Returns:
//   - *vault.Config: a configuration that reaches the server.
func kvServer(t *testing.T, secrets map[string]string) *vault.Config {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		value, ok := secrets[request.URL.Path[len("/v1/secret/data/"):]]

		switch {
		case request.Header.Get("X-Vault-Token") != "agent-token":
			writer.WriteHeader(http.StatusForbidden)
		case !ok:
			writer.WriteHeader(http.StatusNotFound)
		default:
			body, err := json.Marshal(map[string]any{
				"data": map[string]any{"data": map[string]string{"value": value}, "metadata": map[string]int{"version": 1}},
			})
			if err != nil {
				writer.WriteHeader(http.StatusInternalServerError)

				return
			}

			_, _ = writer.Write(body)
		}
	}))
	t.Cleanup(server.Close)

	return &vault.Config{
		Auth: vault.Auth{
			Read:   func(string) ([]byte, error) { return []byte("agent-token\n"), nil },
			Method: vault.MethodToken, Mount: "", Role: "", TokenFile: "/token", RoleID: "", SecretIDFile: "",
		},
		Address: server.URL, Namespace: "", ServerName: "", CA: nil, Timeout: time.Second, AllowHTTP: true,
	}
}

// TestOpenSecrets covers reading the secrets a configuration keeps in Vault.
// The URI and the client secret are filled in. Each password gets a source
// that reads it again at each login.
func TestOpenSecrets(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	cfg.Vault = kvServer(t, map[string]string{"uri": "postgres://db", "oidc": "client-secret", "bmc": "calvin"})
	cfg.Store.URIRef = &vault.Ref{Mount: "secret", Path: "uri", Key: "value"}
	cfg.API = &config.API{
		PublicURL: nil, Listen: "", TrustedProxies: nil, ClientSecretRef: &vault.Ref{Mount: "secret", Path: "oidc", Key: "value"},
		Auth: auth.Config{Web: auth.Client{Issuer: "", ID: "", Secret: ""}, RedirectURL: "", CLI: nil, Roles: auth.Roles{}},
	}
	cfg.Targets[0].PasswordRef = &vault.Ref{Mount: "secret", Path: "bmc", Key: "value"}

	closeSecrets, err := fix.service.openSecrets(t.Context(), &cfg)
	require.NoError(t, err)
	t.Cleanup(closeSecrets)

	assert.Equal(t, secret.Secret("postgres://db"), cfg.Store.URI)
	assert.Equal(t, secret.Secret("client-secret"), cfg.API.Auth.Web.Secret)

	password, err := cfg.Targets[0].Session.Password.Resolve(t.Context())
	require.NoError(t, err)
	assert.Equal(t, secret.Secret("calvin"), password)
}

// TestOpenSecretsFails covers a secret Vault does not hold. gpsu stops
// before it starts any controller.
func TestOpenSecretsFails(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	cfg.Vault = kvServer(t, nil)
	cfg.Targets[0].PasswordRef = &vault.Ref{Mount: "secret", Path: "bmc", Key: "value"}

	err := fix.service.Serve(t.Context(), &cfg)
	require.ErrorIs(t, err, vault.ErrNotFound)
	assert.Contains(t, err.Error(), "servers a password")
	assert.Zero(t, fix.sessions["a"].sends.Load())
}

// TestOpenSecretsNone covers a configuration without Vault. Nothing is read.
func TestOpenSecretsNone(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")

	closeSecrets, err := fix.service.openSecrets(t.Context(), &cfg)
	require.NoError(t, err)

	closeSecrets()
}
