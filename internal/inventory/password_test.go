// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/inventory/mocks"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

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

	credential, err := service.credential(&server, "r730xd")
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

	_, err := service.credential(&server, "r730xd")
	require.ErrorIs(t, err, ErrPassword)
	require.ErrorIs(t, err, errNoSealKey)

	server.PasswordVault = &config.VaultSecret{Mount: "", Path: "gpsu/r730xd", Key: "password"}

	_, err = service.credential(&server, "r730xd")
	require.ErrorIs(t, err, ErrPassword)
	require.ErrorIs(t, err, errNoVault)
}

// TestSealedPasswordFails covers a sealed password that cannot be read. The
// store may fail. The key that sealed it may be gone. Either fails the
// login.
func TestSealedPasswordFails(t *testing.T) {
	t.Parallel()

	database := mocks.NewMockStore(t)
	database.EXPECT().Server(mock.Anything, "r730xd").Return(store.Server{}, errBroken).Once()

	password := sealedPassword{store: database, keys: keyring(t, "a"), name: "r730xd"}

	_, err := password.Resolve(t.Context())
	require.ErrorIs(t, err, errBroken)

	sealed, keyID := keyring(t, "b").Seal("calvin", sealPrefix+"r730xd")
	database.EXPECT().Server(mock.Anything, "r730xd").Return(store.Server{KeyID: keyID, SealedPassword: sealed}, nil)

	_, err = password.Resolve(t.Context())
	require.Error(t, err)
}

// TestSealedPasswordBoundToServer covers a sealed password copied to another
// server. It does not open there.
func TestSealedPasswordBoundToServer(t *testing.T) {
	t.Parallel()

	keys := keyring(t, "a")
	sealed, keyID := keys.Seal("calvin", sealPrefix+"r730xd")

	database := mocks.NewMockStore(t)
	database.EXPECT().Server(mock.Anything, "r720").Return(store.Server{KeyID: keyID, SealedPassword: sealed}, nil)

	_, err := sealedPassword{store: database, keys: keys, name: "r720"}.Resolve(t.Context())
	require.Error(t, err)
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
