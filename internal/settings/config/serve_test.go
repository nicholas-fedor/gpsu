// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// TestLoadServeMinimal covers an empty file. Every setting takes its
// default. These include the listener, the store, and the backups.
func TestLoadServeMinimal(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("/etc/gpsu/config.yaml", filesOf(map[string]string{"/etc/gpsu/config.yaml": "{}\n"}))
	require.NoError(t, err)

	assert.Equal(t, Serve{
		MetricsListen: DefaultMetricsListen,
		Store: Store{
			Driver: store.DriverSQLite, Path: DefaultStorePath, URI: "",
			RawRetention: DefaultRawRetention, RollupRetention: DefaultRollupRetention,
		},
		Backups:         Backups{Dir: DefaultBackupDir, Hour: 3, Minute: 0, Keep: DefaultBackupKeep, Scheduled: true},
		LongestOverride: DefaultLongestOverride,
		Learning: Learning{
			Target: DefaultLearningTarget, Margin: DefaultLearningMargin, Step: DefaultLearningStep,
			Window: DefaultLearningWindow, MinWindows: DefaultLearningMinWindows, Hour: 4, Minute: 0,
		},
		Source: "{}\n",
	}, serve)
}

// TestLoadServeFull covers the metrics listener and the store settings.
func TestLoadServeFull(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{
		"config.yaml": `metrics:
  listen: 127.0.0.1:9000
store:
  path: /data/gpsu.db
  rawRetention: 72h
  rollupRetention: 8760h
`,
	}))
	require.NoError(t, err)

	assert.Equal(t, "127.0.0.1:9000", serve.MetricsListen)
	assert.Equal(t, Store{
		Driver: store.DriverSQLite, Path: "/data/gpsu.db", URI: "",
		RawRetention: 72 * time.Hour, RollupRetention: 8760 * time.Hour,
	}, serve.Store)
}

// TestLoadServeRejects covers each invalid file. Every one is an invalid
// setting. The process then exits with code 2 before touching a BMC.
func TestLoadServeRejects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		config string
	}{
		{name: "query in store path", config: "store: {path: 'gpsu.db?mode=ro'}\n"},
		{name: "zero retention", config: "store: {rawRetention: 0s}\n"},
		{name: "unknown driver", config: "store: {driver: mysql}\n"},
		{name: "sqlite with a URI file", config: "store: {uriFile: password}\n"},
		{name: "postgres without a URI file", config: "store: {driver: postgres}\n"},
		{name: "postgres with a path", config: "store: {driver: postgres, path: x, uriFile: password}\n"},
		{name: "missing URI file", config: "store: {driver: postgres, uriFile: missing}\n"},
		{name: "empty URI file", config: "store: {driver: postgres, uriFile: empty}\n"},
		{name: "unknown key", config: "color: blue\n"},
		{name: "servers in the file", config: "servers: []\n"},
		{name: "profiling without an API", config: "profiling: {api: true}\n"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := LoadServe("config.yaml", filesOf(map[string]string{
				"config.yaml": test.config, "password": "p", "empty": "\n",
			}))
			require.ErrorIs(t, err, ErrInvalidSetting)
		})
	}
}

// TestLoadServePostgres covers a PostgreSQL store. The URI is read from its
// file and trimmed. It is kept secret.
func TestLoadServePostgres(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{
		"config.yaml": `store:
  driver: postgres
  uriFile: /run/secrets/db/uri
`,
		"/run/secrets/db/uri": "postgres://gpsu:hunter2@gpsu-db-rw:5432/gpsu\n",
	}))
	require.NoError(t, err)

	assert.Equal(t, store.DriverPostgres, serve.Store.Driver)
	assert.Equal(t, secret.Secret("postgres://gpsu:hunter2@gpsu-db-rw:5432/gpsu"), serve.Store.URI)
	assert.Empty(t, serve.Store.Path)
	assert.NotContains(t, serve.Store.URI.String(), "hunter2")
}

// TestLoadServeFileErrors covers a missing file and one that cannot be read.
func TestLoadServeFileErrors(t *testing.T) {
	t.Parallel()

	_, err := LoadServe("missing.yaml", filesOf(nil))
	require.ErrorIs(t, err, ErrInvalidSetting)
	assert.Contains(t, err.Error(), "does not exist")

	errDenied := errors.New("permission denied")
	_, err = LoadServe("config.yaml", func(string) ([]byte, error) { return nil, errDenied })
	require.ErrorIs(t, err, ErrInvalidSetting)
	require.ErrorIs(t, err, errDenied)
}

// TestDevExample covers the development stack's example configuration. It
// loads. The stack then starts from it. Its web UI signs in to a local admin.
// Its seal key keeps the servers' passwords.
func TestDevExample(t *testing.T) {
	t.Parallel()

	example, err := os.ReadFile(filepath.Join("..", "..", "..", "build", "docker", "dev", "gpsu.example.yaml"))
	require.NoError(t, err)

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{
		"config.yaml": string(example), "/run/secrets/seal-key": strings.Repeat("k", 48),
		"/run/secrets/admin-password-hash": adminHash,
	}))
	require.NoError(t, err)
	require.NotNil(t, serve.API)
	assert.Nil(t, serve.API.Auth, "the stack signs in to a local account only")
	require.NotNil(t, serve.API.Local)
	assert.Equal(t, "admin", serve.API.Local.Users[0].Username)
	assert.Len(t, serve.Seal, 1)
	assert.Equal(t, ":6060", serve.Profiling.Listen)
}
