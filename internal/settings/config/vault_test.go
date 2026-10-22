// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// TestLoadServeVault covers secrets kept in Vault. The vault block resolves
// to the client's settings. Each secret in Vault is left empty with its key
// recorded, for gpsu to read when it starts.
func TestLoadServeVault(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{
		"config.yaml": `vault:
  address: https://vault.example:8200
  caFile: ca.pem
  namespace: lab
  timeout: 3s
  auth:
    method: kubernetes
    role: gpsu
    tokenFile: /var/run/secrets/vault/token
store:
  driver: postgres
  uriVault: {path: gpsu/database, key: uri}
api:
  publicURL: https://gpsu.example
  oidc:
    issuer: https://id.example
    clientID: gpsu
    clientSecretVault: {mount: kv, path: gpsu/oidc, key: secret}
  roles: {admins: [admins]}
servers:
  - name: r730xd
    host: idrac.example
    username: gpsu
    passwordVault: {path: gpsu/r730xd, key: password}
    template: quiet
`,
		"ca.pem": testCA,
	}))
	require.NoError(t, err)

	require.NotNil(t, serve.Vault)
	assert.Equal(t, "https://vault.example:8200", serve.Vault.Address)
	assert.Equal(t, "lab", serve.Vault.Namespace)
	assert.Equal(t, 3*time.Second, serve.Vault.Timeout)
	assert.Equal(t, vault.MethodKubernetes, serve.Vault.Auth.Method)
	assert.Equal(t, []byte(testCA), serve.Vault.CA)

	assert.Empty(t, serve.Store.URI)
	assert.Equal(t, &vault.Ref{Mount: "secret", Path: "gpsu/database", Key: "uri"}, serve.Store.URIRef)
	assert.Empty(t, serve.API.Auth.Web.Secret)
	assert.Equal(t, &vault.Ref{Mount: "kv", Path: "gpsu/oidc", Key: "secret"}, serve.API.ClientSecretRef)

	target := serve.Targets[0]
	assert.Nil(t, target.Session.Password)
	assert.Equal(t, &vault.Ref{Mount: "secret", Path: "gpsu/r730xd", Key: "password"}, target.PasswordRef)
}

// TestLoadServeVaultRejects covers each invalid use of Vault.
func TestLoadServeVaultRejects(t *testing.T) {
	t.Parallel()

	const (
		vaultBlock = "vault: {address: https://vault.example, auth: {method: token, tokenFile: /t}}\n"
		server     = "servers:\n  - {name: n, host: h, username: u, template: quiet, "
	)

	tests := map[string]string{
		"no vault block":    server + "passwordVault: {path: p, key: k}}\n",
		"both sources":      vaultBlock + server + "passwordFile: password, passwordVault: {path: p, key: k}}\n",
		"no source":         server + "{}}\n",
		"no key":            vaultBlock + server + "passwordVault: {path: p}}\n",
		"unsafe path":       vaultBlock + server + "passwordVault: {path: ../p, key: k}}\n",
		"plain http":        "vault: {address: http://vault.example, auth: {method: token, tokenFile: /t}}\n" + server + "passwordFile: password}\n",
		"unknown method":    "vault: {address: https://vault.example, auth: {method: ldap}}\n" + server + "passwordFile: password}\n",
		"no role":           "vault: {address: https://vault.example, auth: {method: jwt, tokenFile: /t}}\n" + server + "passwordFile: password}\n",
		"missing CA":        "vault: {address: https://vault.example, caFile: missing, auth: {method: token, tokenFile: /t}}\n" + server + "passwordFile: password}\n",
		"zero timeout":      "vault: {address: https://vault.example, timeout: 0s, auth: {method: token, tokenFile: /t}}\n" + server + "passwordFile: password}\n",
		"URI with no block": "store: {driver: postgres, uriVault: {path: p, key: k}}\n" + server + "passwordFile: password}\n",
	}

	for name, config := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := LoadServe("config.yaml", filesOf(map[string]string{"config.yaml": config, "password": "p"}))
			require.ErrorIs(t, err, ErrInvalidSetting)
		})
	}
}

// testCA is a CA certificate for the vault block's caFile.
const testCA = `-----BEGIN CERTIFICATE-----
MIIBdDCCARugAwIBAgIUcrsWS20BgEwvn7v0aw+HANPRFIwwCgYIKoZIzj0EAwIw
EDEOMAwGA1UEAwwFdmF1bHQwHhcNMjYxMDIyMjEwMzMwWhcNMzYxMDE5MjEwMzMw
WjAQMQ4wDAYDVQQDDAV2YXVsdDBZMBMGByqGSM49AgEGCCqGSM49AwEHA0IABIVc
1vIbAFJW4ZMxK2JiQSOBE2HxCxY62NRj1+mr8KDtrGcp0huyjMWIPKwjvdBk/yrK
2QZeJl6fXBrCCuKZNGqjUzBRMB0GA1UdDgQWBBT2dnU4q1yWUjPqb7lLkWHr/RCP
dTAfBgNVHSMEGDAWgBT2dnU4q1yWUjPqb7lLkWHr/RCPdTAPBgNVHRMBAf8EBTAD
AQH/MAoGCCqGSM49BAMCA0cAMEQCIBIVgQNv6wuO93n7zcu8MU/j90tnbvkV4Whk
O7oUPSNMAiAjg2PouKsDSj6yBSgH50DVfntWTlJlETbEVDnT27eu6Q==
-----END CERTIFICATE-----
`
