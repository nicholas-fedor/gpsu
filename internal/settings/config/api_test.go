// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLoadServeAPI covers an API block. The public URL loses its trailing
// slash. The listener takes its default. The trusted proxies are carried
// over.
func TestLoadServeAPI(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{
		"config.yaml": "api:\n  publicURL: https://gpsu.example/\n  trustedProxies: [10.0.0.0/8, 192.0.2.1]\n",
	}))
	require.NoError(t, err)
	require.NotNil(t, serve.API)
	assert.Equal(t, "https://gpsu.example", serve.API.PublicURL.String())
	assert.Equal(t, DefaultAPIListen, serve.API.Listen)
	assert.Equal(t, []string{"10.0.0.0/8", "192.0.2.1"}, serve.API.TrustedProxies)
}

// TestLoadServeNoAPI covers a file without an API block. It yields no API.
func TestLoadServeNoAPI(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{"config.yaml": "{}\n"}))
	require.NoError(t, err)
	assert.Nil(t, serve.API)
}

// TestLoadServeAPIRejects covers each invalid API block.
func TestLoadServeAPIRejects(t *testing.T) {
	t.Parallel()

	for name, api := range map[string]string{
		"no public URL":               "api: {listen: ':8080'}",
		"relative public URL":         "api:\n  publicURL: gpsu.example",
		"public URL with a path":      "api:\n  publicURL: https://gpsu.example/fans",
		"public URL with credentials": "api:\n  publicURL: https://u:p@gpsu.example",
		"ftp public URL":              "api:\n  publicURL: ftp://gpsu.example",
		"bad proxy":                   "api:\n  publicURL: https://gpsu.example\n  trustedProxies: [gateway]",
		"identity provider":           "api:\n  publicURL: https://gpsu.example\n  oidc: {issuer: i}",
	} {
		_, err := LoadServe("config.yaml", filesOf(map[string]string{"config.yaml": api}))
		require.ErrorIs(t, err, ErrInvalidSetting, name)
	}
}
