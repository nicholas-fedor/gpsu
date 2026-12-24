// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// TestVault covers secrets kept in Vault. The Vault settings resolve to the
// client's settings. Each secret in Vault is left empty with its key
// recorded. gpsu reads it when it starts.
func TestVault(t *testing.T) {
	t.Parallel()

	serve, err := resolve(map[string]string{
		"GPSU_PUBLIC_URL": publicURL, "GPSU_VAULT_ADDRESS": "https://vault.example:8200",
		"GPSU_VAULT_CA_FILE": "ca.pem", "GPSU_VAULT_NAMESPACE": "lab", "GPSU_VAULT_TIMEOUT": "3s",
		"GPSU_VAULT_AUTH_METHOD": "kubernetes", "GPSU_VAULT_AUTH_ROLE": "gpsu",
		"GPSU_VAULT_TOKEN_FILE": "/var/run/secrets/vault/token", "GPSU_STORE_DRIVER": "postgres",
		"GPSU_STORE_URI_VAULT": "gpsu/database#uri",
	}, map[string]string{"ca.pem": testCA})
	require.NoError(t, err)

	require.NotNil(t, serve.Vault)
	assert.Equal(t, "https://vault.example:8200", serve.Vault.Address)
	assert.Equal(t, "lab", serve.Vault.Namespace)
	assert.Equal(t, 3*time.Second, serve.Vault.Timeout)
	assert.Equal(t, vault.MethodKubernetes, serve.Vault.Auth.Method)
	assert.Equal(t, []byte(testCA), serve.Vault.CA)

	assert.Empty(t, serve.Store.URI)
	assert.Equal(t, &vault.Ref{Mount: "secret", Path: "gpsu/database", Key: "uri"}, serve.Store.URIRef)
}

// TestVaultRejects covers each invalid use of Vault and of the database
// settings. Each error says once that a setting is invalid.
func TestVaultRejects(t *testing.T) {
	t.Parallel()

	token := map[string]string{
		"GPSU_VAULT_ADDRESS": "https://vault.example", "GPSU_VAULT_AUTH_METHOD": "token", "GPSU_VAULT_TOKEN_FILE": "/t",
	}

	for name, env := range map[string]map[string]string{
		"no address": {"GPSU_STORE_DRIVER": "postgres", "GPSU_STORE_URI_VAULT": "p#k"},
		"both sources": {
			"GPSU_STORE_DRIVER": "postgres", "GPSU_STORE_URI_FILE": "password", "GPSU_STORE_URI_VAULT": "p#k",
		},
		"no key":           {"GPSU_STORE_DRIVER": "postgres", "GPSU_STORE_URI_VAULT": "p"},
		"unsafe path":      {"GPSU_STORE_DRIVER": "postgres", "GPSU_STORE_URI_VAULT": "../p#k"},
		"plain http":       {"GPSU_VAULT_ADDRESS": "http://vault.example"},
		"http switch":      {"GPSU_VAULT_ALLOW_HTTP": "maybe"},
		"unknown method":   {"GPSU_VAULT_AUTH_METHOD": "ldap"},
		"no role":          {"GPSU_VAULT_AUTH_METHOD": "jwt"},
		"missing CA":       {"GPSU_VAULT_CA_FILE": "missing"},
		"zero timeout":     {"GPSU_VAULT_TIMEOUT": "0s"},
		"unread timeout":   {"GPSU_VAULT_TIMEOUT": "soon"},
		"unknown pprof":    {"GPSU_PPROF_API": "maybe"},
		"unknown driver":   {"GPSU_STORE_DRIVER": "mysql"},
		"query in path":    {"GPSU_STORE_PATH": "gpsu.db?mode=ro"},
		"sqlite with URI":  {"GPSU_STORE_URI_FILE": "password"},
		"postgres, no URI": {"GPSU_STORE_DRIVER": "postgres"},
		"postgres, path": {
			"GPSU_STORE_DRIVER": "postgres", "GPSU_STORE_PATH": "x", "GPSU_STORE_URI_FILE": "password",
		},
		"empty URI file": {"GPSU_STORE_DRIVER": "postgres", "GPSU_STORE_URI_FILE": "empty"},
	} {
		merged := map[string]string{"GPSU_PUBLIC_URL": publicURL}

		if name != "no address" {
			maps.Copy(merged, token)
		}

		maps.Copy(merged, env)

		_, err := resolve(merged, map[string]string{"password": "p", "empty": "\n"})
		require.ErrorIs(t, err, ErrInvalidSetting, name)
		assert.Equal(t, 1, strings.Count(err.Error(), ErrInvalidSetting.Error()), "%s: %s", name, err)
	}
}

// testCA is a CA certificate for GPSU_VAULT_CA_FILE.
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
