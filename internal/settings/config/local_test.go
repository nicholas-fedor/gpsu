// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// adminHash is a valid Argon2id hash from the reference argon2 command.
const adminHash = "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$QKHrg5tayLGcN+Y0HVPNaBqykOVLUxlMkZycXE1uWRM"

// TestLoadServeLocal covers an API with local accounts and no identity
// provider. Each account keeps its role. A hash from a file is read now. One
// in Vault is left for startup. No roles block is needed.
func TestLoadServeLocal(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{
		"config.yaml": `vault: {address: https://vault.example, auth: {method: token, tokenFile: /t}}
api:
  publicURL: http://127.0.0.1:8080
  local:
    users:
      - {username: admin, role: admin, passwordHashFile: /run/secrets/admin}
      - {username: ops, role: operator, passwordHashVault: {path: gpsu/ops, key: hash}}
`,
		"/run/secrets/admin": adminHash + "\n",
		"password":           "p",
	}))
	require.NoError(t, err)
	require.NotNil(t, serve.API)

	assert.Nil(t, serve.API.Auth, "no identity provider")
	assert.Empty(t, serve.API.ProviderName)
	require.NotNil(t, serve.API.Local)
	assert.Equal(t, []LocalUser{
		{HashRef: nil, Username: "admin", Role: auth.RoleAdmin, Hash: secret.Secret(adminHash)},
		{
			HashRef:  &vault.Ref{Mount: "secret", Path: "gpsu/ops", Key: "hash"},
			Username: "ops", Role: auth.RoleOperator, Hash: "",
		},
	}, serve.API.Local.Users)
}

// TestLoadServeLocalAndProvider covers local accounts beside an identity
// provider. The provider's name labels its button.
func TestLoadServeLocalAndProvider(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{
		"config.yaml": `api:
  publicURL: https://gpsu.example
  oidc: {name: Authentik, issuer: https://auth.example/, clientID: web, clientSecretFile: secret}
  roles: {admins: [gpsu-admins]}
  local:
    users: [{username: breakglass, role: admin, passwordHashFile: hash}]
`,
		"secret": "s", "hash": adminHash, "password": "p",
	}))
	require.NoError(t, err)
	require.NotNil(t, serve.API.Auth)
	require.NotNil(t, serve.API.Local)
	assert.Equal(t, "Authentik", serve.API.ProviderName)
	assert.Len(t, serve.API.Local.Users, 1)
}

// TestLoadServeNoSignIn covers an API without oidc or local. Local sign-in is
// always on. The owner's setup makes the first account.
func TestLoadServeNoSignIn(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{
		"config.yaml": "api:\n  publicURL: https://gpsu.example\n",
	}))
	require.NoError(t, err)
	require.NotNil(t, serve.API)
	assert.Nil(t, serve.API.Local)
}

// TestLoadServeLocalRejects covers each invalid local account.
func TestLoadServeLocalRejects(t *testing.T) {
	t.Parallel()

	const head = "api:\n  publicURL: https://gpsu.example\n"

	tests := map[string]struct {
		want string
		api  string
	}{
		"bad username":      {api: head + "  local: {users: [{username: Admin, role: admin, passwordHashFile: hash}]}", want: "username"},
		"duplicate":         {api: head + "  local: {users: [{username: a, role: admin, passwordHashFile: hash}, {username: a, role: viewer, passwordHashFile: hash}]}", want: "used twice"},
		"unknown role":      {api: head + "  local: {users: [{username: a, role: root, passwordHashFile: hash}]}", want: "role"},
		"no hash":           {api: head + "  local: {users: [{username: a, role: admin}]}", want: "passwordHashFile or"},
		"missing hash file": {api: head + "  local: {users: [{username: a, role: admin, passwordHashFile: missing}]}", want: "passwordHashFile"},
		"plain password":    {api: head + "  local: {users: [{username: a, role: admin, passwordHashFile: password}]}", want: "argon2id"},
		"vault, no block":   {api: head + "  local: {users: [{username: a, role: admin, passwordHashVault: {path: p, key: k}}]}", want: "passwordHashVault"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := LoadServe("config.yaml", filesOf(map[string]string{
				"config.yaml": test.api, "password": "p", "hash": adminHash,
			}))
			require.ErrorIs(t, err, ErrInvalidSetting)
			assert.ErrorContains(t, err, test.want)
		})
	}
}
