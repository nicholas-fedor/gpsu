// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// apiServers is a valid servers list for configuration files with an API.
const apiServers = `servers:
  - {name: r730xd, host: h, username: u, password: {file: password}, template: quiet}
`

// TestLoadServeAPI covers an API block. The web client's secret is read. The
// command-line clients and roles are carried over. The callback is built on the
// public URL.
func TestLoadServeAPI(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{
		"config.yaml": `api:
  publicURL: https://gpsu.example/
  trustedProxies: [10.0.0.0/8, 192.0.2.1]
  oidc:
    issuer: https://auth.example/application/o/gpsu/
    clientID: web
    clientSecret: {file: /run/secrets/oidc}
    cli:
      - {issuer: https://auth.example/application/o/gpsu-cli/, clientID: cli}
  roles:
    admins: [gpsu-admins]
    operators: [gpsu-operators]
    viewers: [gpsu-viewers]
` + apiServers,
		"/run/secrets/oidc": "s3cret\n",
		"password":          "p",
	}))
	require.NoError(t, err)
	require.NotNil(t, serve.API)

	assert.Equal(t, "https://gpsu.example", serve.API.PublicURL.String())
	assert.Equal(t, DefaultAPIListen, serve.API.Listen)
	assert.Equal(t, []string{"10.0.0.0/8", "192.0.2.1"}, serve.API.TrustedProxies)
	assert.Equal(t, auth.Config{
		Web: auth.Client{
			Issuer: "https://auth.example/application/o/gpsu/", ID: "web", Secret: secret.Secret("s3cret"),
		},
		RedirectURL: "https://gpsu.example/auth/callback",
		CLI:         []auth.Client{{Issuer: "https://auth.example/application/o/gpsu-cli/", ID: "cli", Secret: ""}},
		Roles: auth.Roles{
			Admins: []string{"gpsu-admins"}, Operators: []string{"gpsu-operators"}, Viewers: []string{"gpsu-viewers"},
		},
	}, serve.API.Auth)
}

// TestLoadServeNoAPI covers a file without an API block: no API.
func TestLoadServeNoAPI(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{"config.yaml": apiServers, "password": "p"}))
	require.NoError(t, err)
	assert.Nil(t, serve.API)
}

// TestLoadServeAPIRejects covers each invalid API block.
func TestLoadServeAPIRejects(t *testing.T) {
	t.Parallel()

	const oidc = `
  oidc: {issuer: https://auth.example/, clientID: web, clientSecret: {file: secret}}
  roles: {admins: [a]}
`

	tests := []struct {
		name string
		api  string
	}{
		{name: "no public URL", api: "api:" + oidc},
		{name: "relative public URL", api: "api:\n  publicURL: gpsu.example" + oidc},
		{name: "public URL with a path", api: "api:\n  publicURL: https://gpsu.example/fans" + oidc},
		{name: "public URL with credentials", api: "api:\n  publicURL: https://u:p@gpsu.example" + oidc},
		{name: "ftp public URL", api: "api:\n  publicURL: ftp://gpsu.example" + oidc},
		{name: "bad proxy", api: "api:\n  publicURL: https://gpsu.example\n  trustedProxies: [gateway]" + oidc},
		{
			name: "no issuer",
			api:  "api:\n  publicURL: https://gpsu.example\n  oidc: {clientID: w, clientSecret: {file: secret}}\n  roles: {admins: [a]}",
		},
		{
			name: "missing secret file",
			api: "api:\n  publicURL: https://gpsu.example\n" +
				"  oidc: {issuer: i, clientID: w, clientSecret: {file: missing}}\n  roles: {admins: [a]}",
		},
		{
			name: "empty secret file",
			api: "api:\n  publicURL: https://gpsu.example\n" +
				"  oidc: {issuer: i, clientID: w, clientSecret: {file: empty}}\n  roles: {admins: [a]}",
		},
		{
			name: "CLI client without an ID",
			api: "api:\n  publicURL: https://gpsu.example\n" +
				"  oidc: {issuer: i, clientID: w, clientSecret: {file: secret}, cli: [{issuer: i}]}\n  roles: {admins: [a]}",
		},
		{
			name: "no roles",
			api:  "api:\n  publicURL: https://gpsu.example\n  oidc: {issuer: i, clientID: w, clientSecret: {file: secret}}",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := LoadServe("config.yaml", filesOf(map[string]string{
				"config.yaml": test.api + "\n" + apiServers, "password": "p", "secret": "s", "empty": " \n",
			}))
			require.ErrorIs(t, err, ErrInvalidSetting)
		})
	}
}
