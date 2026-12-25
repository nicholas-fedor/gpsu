// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/inventory/mocks"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// sealedRow returns a stored server with a sealed password.
//
// Parameters:
//   - t: the test.
//   - keys: seal the password.
//   - server: the server's settings.
//   - password: the password.
//
// Returns:
//   - store.Server: the stored server.
func sealedRow(t *testing.T, keys *seal.Keyring, server config.Server, password secret.Secret) store.Server {
	t.Helper()

	document, err := json.Marshal(&server)
	require.NoError(t, err)

	sealed, keyID := keys.Seal(password, sealPrefix+server.Name)

	return store.Server{Name: server.Name, Settings: string(document), KeyID: keyID, SealedPassword: sealed}
}

// TestCredentialInVault covers a password named in Vault. It is read from
// Vault at each login. Nothing is sealed.
func TestCredentialInVault(t *testing.T) {
	t.Parallel()

	secrets := mocks.NewMockSecrets(t)
	secrets.EXPECT().Secret(vault.Ref{Mount: "secret", Path: "gpsu/r730xd", Key: "password"}).Return(vault.Secret{})

	service := New(Config{
		Store: nil, Fleet: nil, Keys: nil, Secrets: secrets, Log: &warnings{}, Now: time.Now, Passive: false,
	})

	server := settings("r730xd")
	server.PasswordVault = &config.VaultSecret{Mount: "", Path: "gpsu/r730xd", Key: "password"}

	keyID, sealed, err := service.passwordOf(&server, "", nil)
	require.NoError(t, err)
	assert.Empty(t, keyID)
	assert.Nil(t, sealed)

	credential, err := service.credential(&server, &store.Server{Name: "r730xd"})
	require.NoError(t, err)
	assert.Equal(t, vault.Secret{}, credential)
}

// TestCredentialUnreachable covers a password gpsu cannot reach. One in
// Vault needs Vault set up. One encrypted with the seal key needs the key.
// Each says which.
func TestCredentialUnreachable(t *testing.T) {
	t.Parallel()

	service := New(Config{
		Store: nil, Fleet: nil, Keys: nil, Secrets: nil, Log: &warnings{}, Now: time.Now, Passive: false,
	})

	server := settings("r730xd")

	_, err := service.credential(&server, &store.Server{Name: "r730xd"})
	require.ErrorIs(t, err, ErrPassword)
	require.ErrorIs(t, err, errNoSealKey)

	server.PasswordVault = &config.VaultSecret{Mount: "", Path: "gpsu/r730xd", Key: "password"}

	_, err = service.credential(&server, &store.Server{Name: "r730xd"})
	require.ErrorIs(t, err, ErrPassword)
	require.ErrorIs(t, err, errNoVault)
}

// TestSealedPassword covers the password a login opens. One whose key is gone fails
// the login. So does one copied from another server.
func TestSealedPassword(t *testing.T) {
	t.Parallel()

	keys := keyring(t, "a")
	row := sealedRow(t, keys, settings("r730xd"), "calvin")

	for name, test := range map[string]struct {
		keys   *seal.Keyring
		server string
		want   secret.Secret
	}{
		"opened":              {keys: keys, server: "r730xd", want: "calvin"},
		"key gone":            {keys: keyring(t, "b"), server: "r730xd"},
		"from another server": {keys: keys, server: "r720"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			password, err := sealedPassword{
				keys: test.keys, server: test.server, keyID: row.KeyID, sealed: row.SealedPassword,
			}.Resolve(t.Context())
			assert.Equal(t, test.want, password)
			assert.Equal(t, test.want == "", err != nil)
		})
	}
}

// TestResealFails covers a password sealed again that cannot be stored. The
// stored server stays as it was.
func TestResealFails(t *testing.T) {
	t.Parallel()

	sealed, keyID := keyring(t, "a").Seal("calvin", sealPrefix+"r730xd")
	row := store.Server{Name: "r730xd", KeyID: keyID, SealedPassword: sealed}

	database := mocks.NewMockStore(t)
	database.EXPECT().UpdateServer(mock.Anything, mock.Anything).Return(errBroken)

	service := New(Config{
		Store: database, Fleet: nil, Keys: seal.NewKeyring(key(t, "b"), key(t, "a")), Secrets: nil, Log: &warnings{},
		Now: time.Now, Passive: false,
	})

	require.ErrorIs(t, service.reseal(t.Context(), &row), errBroken)
	assert.Equal(t, keyID, row.KeyID)
}
