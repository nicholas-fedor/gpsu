// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package credentials

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/adrg/xdg"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sample returns a sign-in to gpsu.example.
//
// Returns:
//   - Credentials: the sign-in.
func sample() Credentials {
	return Credentials{
		Expiry: time.Date(2026, time.October, 22, 13, 0, 0, 0, time.UTC), Server: "https://gpsu.example",
		Issuer: "https://id.example", ClientID: "gpsu-cli", TokenURL: "https://id.example/token",
		AccessToken: "access", RefreshToken: "refresh",
	}
}

// TestStore covers keeping a sign-in. Before any, the store is signed out.
// A saved sign-in loads whole with its tokens. Only the user may read the
// file and its directory. Deleting it signs out. Deleting nothing is fine.
func TestStore(t *testing.T) {
	t.Parallel()

	store := NewStore(filepath.Join(t.TempDir(), "gpsu", "credentials.json"))

	_, err := store.Load()
	require.ErrorIs(t, err, ErrSignedOut)

	saved := sample()
	require.NoError(t, store.Save(&saved))

	loaded, err := store.Load()
	require.NoError(t, err)
	assert.Equal(t, saved, loaded)

	file, err := os.Stat(store.Path())
	require.NoError(t, err)
	dir, err := os.Stat(filepath.Dir(store.Path()))
	require.NoError(t, err)

	// Windows has no Unix permission bits. Go reports every file there as 0666
	// and every directory as 0777.
	if runtime.GOOS != "windows" {
		assert.Equal(t, os.FileMode(fileMode), file.Mode().Perm())
		assert.Equal(t, os.FileMode(dirMode), dir.Mode().Perm())
	}

	require.NoError(t, store.Delete())
	require.NoError(t, store.Delete())

	_, err = store.Load()
	require.ErrorIs(t, err, ErrSignedOut)
}

// TestStoreFailures covers a file that is not a sign-in and a directory that
// cannot be made.
func TestStoreFailures(t *testing.T) {
	t.Parallel()

	garbled := NewStore(filepath.Join(t.TempDir(), "credentials.json"))
	require.NoError(t, os.WriteFile(garbled.Path(), []byte("{"), fileMode))

	_, err := garbled.Load()
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrSignedOut)

	blocker := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(blocker, nil, fileMode))

	saved := sample()
	require.Error(t, NewStore(filepath.Join(blocker, "credentials.json")).Save(&saved))

	unreadable := NewStore(t.TempDir())
	require.NoError(t, os.WriteFile(filepath.Join(unreadable.Path(), "kept"), nil, fileMode))

	_, err = unreadable.Load()
	require.Error(t, err)
	require.Error(t, unreadable.Delete(), "a directory with files is not removed")
}

// TestDefaultPath covers the file's place under the XDG state directory.
// It sets the environment. It therefore does not run in parallel.
func TestDefaultPath(t *testing.T) {
	state := t.TempDir()

	t.Cleanup(xdg.Reload)
	t.Setenv("XDG_STATE_HOME", state)
	xdg.Reload()

	assert.Equal(t, filepath.Join(state, "gpsu", "credentials.json"), DefaultPath())
}
