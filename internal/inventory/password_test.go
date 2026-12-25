// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory

import (
	"encoding/json"
	"strings"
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

// TestSealedPasswordFails covers a sealed password that cannot be read. The
// store may fail. The key that sealed it may be gone. Either fails the
// login.
func TestSealedPasswordFails(t *testing.T) {
	t.Parallel()

	database := mocks.NewMockStore(t)
	database.EXPECT().Server(mock.Anything, "r730xd").Return(store.Server{}, errBroken).Once()

	row := sealedRow(t, keyring(t, "b"), settings("r730xd"), "calvin")
	password := sealedPassword{
		store: database, keys: keyring(t, "a"), host: "r730xd.example", username: "gpsu", made: row,
	}

	_, err := password.Resolve(t.Context())
	require.ErrorIs(t, err, errBroken)

	database.EXPECT().Server(mock.Anything, "r730xd").Return(row, nil)

	_, err = password.Resolve(t.Context())
	require.Error(t, err)
}

// TestSealedPasswordBoundToServer covers a sealed password copied to another
// server. It does not open there.
func TestSealedPasswordBoundToServer(t *testing.T) {
	t.Parallel()

	keys := keyring(t, "a")
	copied, other := sealedRow(t, keys, settings("r720"), "root"), sealedRow(t, keys, settings("r730xd"), "calvin")

	copied.KeyID, copied.SealedPassword = other.KeyID, other.SealedPassword

	database := mocks.NewMockStore(t)
	database.EXPECT().Server(mock.Anything, "r720").Return(copied, nil)

	_, err := sealedPassword{
		store: database, keys: keys, host: "r720.example", username: "gpsu", made: copied,
	}.Resolve(t.Context())
	require.Error(t, err)
}

// TestSealedPasswordKept covers which password a login uses once the server
// changed. A new password for the same login is used at once. The old one stays
// for an iDRAC the server no longer logs in to.
func TestSealedPasswordKept(t *testing.T) {
	t.Parallel()

	keys, server := keyring(t, "a"), settings("r730xd")
	made := sealedRow(t, keys, server, "calvin")

	moved, respelled, otherUser := server, server, server
	moved.Host, respelled.Host, otherUser.Username = "new.example", strings.ToUpper(server.Host)+":623", "root"

	inVault := sealedRow(t, keys, server, "")
	inVault.KeyID, inVault.SealedPassword = "", nil

	for name, test := range map[string]struct {
		failure error
		want    secret.Secret
		row     store.Server
	}{
		"same login":        {row: sealedRow(t, keys, server, "hobbes"), want: "hobbes"},
		"same iDRAC":        {row: sealedRow(t, keys, respelled, "hobbes"), want: "hobbes"},
		"another iDRAC":     {row: sealedRow(t, keys, moved, "hobbes"), want: "calvin"},
		"another user":      {row: sealedRow(t, keys, otherUser, "hobbes"), want: "calvin"},
		"password in Vault": {row: inVault, want: "calvin"},
		"unreadable server": {row: store.Server{Name: "r730xd", Settings: "{"}, want: "calvin"},
		"removed server":    {failure: store.ErrNotFound, want: "calvin"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			database := mocks.NewMockStore(t)
			database.EXPECT().Server(mock.Anything, "r730xd").Return(test.row, test.failure)

			password, err := sealedPassword{
				store: database, keys: keys, host: server.Host, username: server.Username, made: made,
			}.Resolve(t.Context())
			require.NoError(t, err)
			assert.Equal(t, test.want, password)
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
