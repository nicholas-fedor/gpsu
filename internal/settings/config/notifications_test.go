// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// gotifyURL is a Gotify target's URL, with a token in Gotify's legacy form.
const gotifyURL = "gotify://gotify.lan/Aabcdefghijklmn?useheader=yes"

// notificationServer is a server entry for the notification tests.
const notificationServer = "servers:\n  - {name: n, host: h, username: u, template: quiet, password: {file: password}}\n"

// TestLoadServeNotifications covers the notifications block. A URL from a
// file is read. A URL in Vault is left for gpsu to read when it starts. The
// minimum severity defaults to info, and private networks are allowed unless
// turned off.
func TestLoadServeNotifications(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{
		"config.yaml": `vault: {address: https://vault.example, auth: {method: token, tokenFile: /t}}
notifications:
  services: [gotify, ntfy]
  targets:
    - {name: phone, url: {file: gotify-url}, minSeverity: warning}
    - {name: team, url: {vault: {path: gpsu/ntfy, key: url}}}
` + notificationServer,
		"gotify-url": gotifyURL + "\n",
		"password":   "p",
	}))
	require.NoError(t, err)
	require.NotNil(t, serve.Notifications)

	assert.Equal(t, notify.Policy{Services: []string{"gotify", "ntfy"}, AllowPrivate: true, AllowLoopback: false},
		serve.Notifications.Policy)
	assert.Equal(t, []Notification{
		{URLRef: nil, Target: notify.Target{URL: secret.Secret(gotifyURL), Name: "phone", MinSeverity: notify.SeverityWarning}},
		{
			URLRef: &vault.Ref{Mount: "secret", Path: "gpsu/ntfy", Key: "url"},
			Target: notify.Target{URL: "", Name: "team", MinSeverity: notify.SeverityInfo},
		},
	}, serve.Notifications.Targets)

	serve, err = LoadServe("config.yaml", filesOf(map[string]string{
		"config.yaml": "notifications: {allowPrivateNetworks: false, targets: []}\n" + notificationServer,
		"password":    "p",
	}))
	require.NoError(t, err)
	assert.False(t, serve.Notifications.Policy.AllowPrivate)
}

// TestLoadServeNotificationsRejects covers each invalid target.
func TestLoadServeNotificationsRejects(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"no name":          "notifications: {targets: [{url: {file: gotify-url}}]}\n",
		"duplicate name":   "notifications: {targets: [{name: a, url: {file: gotify-url}}, {name: a, url: {file: gotify-url}}]}\n",
		"unknown severity": "notifications: {targets: [{name: a, url: {file: gotify-url}, minSeverity: loud}]}\n",
		"no URL":           "notifications: {targets: [{name: a, url: {}}]}\n",
		"unknown service":  "notifications: {targets: [{name: a, url: {file: other-url}}]}\n",
		"refused service":  "notifications: {services: [ntfy], targets: [{name: a, url: {file: gotify-url}}]}\n",
	}

	for name, config := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := LoadServe("config.yaml", filesOf(map[string]string{
				"config.yaml": config + notificationServer, "password": "p",
				"gotify-url": gotifyURL, "other-url": "nosuch://host/x",
			}))
			require.ErrorIs(t, err, ErrInvalidSetting)
		})
	}
}

// TestLoadServeNotificationKeys covers the key that seals targets set in the
// web UI. A key from a file is read. A key in Vault is left for gpsu to read
// when it starts. A short key, and previous keys without a key, are refused.
func TestLoadServeNotificationKeys(t *testing.T) {
	t.Parallel()

	files := map[string]string{
		"key": strings.Repeat("k", 32) + "\n", "old": strings.Repeat("o", 32), "short": "too short", "password": "p",
	}

	files["config.yaml"] = `vault: {address: https://vault.example, auth: {method: token, tokenFile: /t}}
notifications:
  key: {file: key}
  previousKeys: [{file: old}, {vault: {path: gpsu/old-key, key: key}}]
  targets: []
` + notificationServer

	serve, err := LoadServe("config.yaml", filesOf(files))
	require.NoError(t, err)
	assert.Equal(t, []Secret{
		{Ref: nil, Value: secret.Secret(strings.Repeat("k", 32))},
		{Ref: nil, Value: secret.Secret(strings.Repeat("o", 32))},
		{Ref: &vault.Ref{Mount: "secret", Path: "gpsu/old-key", Key: "key"}, Value: ""},
	}, serve.Notifications.Keys)

	for name, config := range map[string]string{
		"short key":        "notifications: {key: {file: short}, targets: []}\n",
		"previous, no key": "notifications: {previousKeys: [{file: old}], targets: []}\n",
		"missing key file": "notifications: {key: {file: missing}, targets: []}\n",
	} {
		files["config.yaml"] = config + notificationServer

		_, err = LoadServe("config.yaml", filesOf(files))
		require.ErrorIs(t, err, ErrInvalidSetting, name)
	}
}
