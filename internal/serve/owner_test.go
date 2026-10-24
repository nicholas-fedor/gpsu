// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/owner"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// TestResetOwner covers resetting the owner from the host. It needs the api
// block. It refuses a database gpsu serve never set up and creates none. It
// tells when gpsu has no owner. With an owner it prints their link.
func TestResetOwner(t *testing.T) {
	t.Parallel()

	daemon := New(logger{})
	path := filepath.Join(t.TempDir(), "gpsu.db")
	cfg := &config.Serve{Store: config.Store{Driver: store.DriverSQLite, Path: path}}

	_, err := daemon.ResetOwner(t.Context(), cfg)
	require.ErrorIs(t, err, errNoAPI)

	public, err := url.Parse("https://gpsu.example")
	require.NoError(t, err)

	cfg.API = &config.API{PublicURL: public}

	_, err = daemon.ResetOwner(t.Context(), cfg)
	require.ErrorIs(t, err, store.ErrNoDatabase)

	_, err = os.Stat(path)
	require.ErrorIs(t, err, fs.ErrNotExist, "no database is created")

	database, err := store.Open(t.Context(), store.DriverSQLite, path)
	require.NoError(t, err)

	_, err = daemon.ResetOwner(t.Context(), cfg)
	require.ErrorIs(t, err, owner.ErrNoOwner)

	require.NoError(t, database.CreateOwner(t.Context(), &store.NewOwner{
		Created: time.Now(), Subject: "local:nick", Username: "nick", Name: "Nick",
		PasswordHash: localHash,
	}))

	reset, err := daemon.ResetOwner(t.Context(), cfg)
	require.NoError(t, err)
	assert.Equal(t, "nick", reset.Username)
	assert.True(t, strings.HasPrefix(reset.URL, "https://gpsu.example/auth/setup/"), reset.URL)
	require.NoError(t, database.Close())
}
