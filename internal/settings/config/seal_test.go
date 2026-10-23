// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// TestLoadServeSealKeys covers the key that seals the secrets gpsu keeps in
// its database. A key from a file is read. A key in Vault is left for gpsu to read
// when it starts. A short key is refused. So are previous keys without a key.
func TestLoadServeSealKeys(t *testing.T) {
	t.Parallel()

	files := map[string]string{
		"key": strings.Repeat("k", 32) + "\n", "old": strings.Repeat("o", 32), "short": "too short", "password": "p",
	}

	files["config.yaml"] = `vault: {address: https://vault.example, auth: {method: token, tokenFile: /t}}
seal:
  keyFile: key
  previousKeyFiles: [old]
  previousKeyVault: [{path: gpsu/old-key, key: key}]
` + notificationServer

	serve, err := LoadServe("config.yaml", filesOf(files))
	require.NoError(t, err)
	assert.Equal(t, []Secret{
		{Ref: nil, Value: secret.Secret(strings.Repeat("k", 32))},
		{Ref: nil, Value: secret.Secret(strings.Repeat("o", 32))},
		{Ref: &vault.Ref{Mount: "secret", Path: "gpsu/old-key", Key: "key"}, Value: ""},
	}, serve.Seal)

	for name, config := range map[string]string{
		"short key":        "seal: {keyFile: short}\n",
		"previous, no key": "seal: {previousKeyFiles: [old]}\n",
		"missing key file": "seal: {keyFile: missing}\n",
	} {
		files["config.yaml"] = config + notificationServer

		_, err = LoadServe("config.yaml", filesOf(files))
		require.ErrorIs(t, err, ErrInvalidSetting, name)
	}
}
