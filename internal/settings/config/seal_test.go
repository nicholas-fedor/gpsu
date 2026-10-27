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

// TestSealKeys covers the key that seals the secrets gpsu keeps in its
// database. A key from a file is read. A key in Vault is left for gpsu to read
// when it starts. A short key is refused. So are previous keys without a key.
func TestSealKeys(t *testing.T) {
	t.Parallel()

	files := map[string]string{"key": strings.Repeat("k", 32) + "\n", "old": strings.Repeat("o", 32), "short": "too"}

	serve, err := resolve(map[string]string{
		"GPSU_PUBLIC_URL": publicURL, "GPSU_VAULT_ADDRESS": "https://vault.example",
		"GPSU_VAULT_AUTH_METHOD": "token", "GPSU_VAULT_TOKEN_FILE": "/t", "GPSU_SEAL_KEY_FILE": "key",
		"GPSU_SEAL_PREVIOUS_KEY_FILES": "old", "GPSU_SEAL_PREVIOUS_KEY_VAULT": "gpsu/old-key#key",
	}, files)
	require.NoError(t, err)
	assert.Equal(t, []Secret{
		{Ref: nil, Value: secret.Secret(strings.Repeat("k", 32))},
		{Ref: nil, Value: secret.Secret(strings.Repeat("o", 32))},
		{Ref: &vault.Ref{Mount: "secret", Path: "gpsu/old-key", Key: "key"}, Value: ""},
	}, serve.Seal)

	for name, env := range map[string]map[string]string{
		"short key":        {"GPSU_SEAL_KEY_FILE": "short"},
		"previous, no key": {"GPSU_SEAL_PREVIOUS_KEY_FILES": "old"},
		"missing key file": {"GPSU_SEAL_KEY_FILE": "missing"},
		"unreadable vault": {"GPSU_SEAL_PREVIOUS_KEY_VAULT": "gpsu/old-key"},
	} {
		env["GPSU_PUBLIC_URL"] = publicURL

		_, err = resolve(env, files)
		require.ErrorIs(t, err, ErrInvalidSetting, name)
	}
}
