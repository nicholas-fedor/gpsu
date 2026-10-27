// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"

	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// publicURL is a public URL every test sets. gpsu needs one.
const publicURL = "https://gpsu.example"

// resolve resolves startup settings from an environment and files.
//
// Parameters:
//   - env: the environment.
//   - files: the files by name.
//
// Returns:
//   - Serve: the resolved configuration.
//   - error: as [Startup.Resolve] returns.
func resolve(env, files map[string]string) (Serve, error) {
	return LoadStartup(func(key string) (string, bool) {
		value, ok := env[key]

		return value, ok
	}).Resolve(filesOf(files))
}

// TestStartupDefaults covers an environment that sets only the public URL.
// Every other setting takes its default. The startup settings list each
// value gpsu started with.
func TestStartupDefaults(t *testing.T) {
	t.Parallel()

	serve, err := resolve(map[string]string{"GPSU_PUBLIC_URL": publicURL + "/", "GPSU_SEAL_KEY_FILE": " "}, nil)
	require.NoError(t, err)

	assert.Equal(t, DefaultMetricsListen, serve.MetricsListen)
	assert.Equal(t, Store{Driver: store.DriverSQLite, Path: DefaultStorePath, URI: "", URIRef: nil}, serve.Store)
	assert.Equal(t, Backups{Dir: DefaultBackupDir}, serve.Backups)
	assert.Equal(t, Profiling{Listen: "", API: false}, serve.Profiling)
	require.NotNil(t, serve.API)
	assert.Equal(t, publicURL, serve.API.PublicURL.String())
	assert.Equal(t, DefaultAPIListen, serve.API.Listen)
	assert.Nil(t, serve.Vault)
	assert.Empty(t, serve.Seal, "a blank variable sets nothing")
	assert.Contains(t, serve.Startup, Setting{Name: "GPSU_PUBLIC_URL", Value: publicURL + "/"})
	assert.Contains(t, serve.Startup, Setting{Name: "GPSU_LISTEN", Value: DefaultAPIListen})
	assert.Len(t, serve.Startup, 5, "each setting with a value, defaults included")
}

// TestStartupSet covers an environment that sets the listeners, the proxies,
// pprof, the store, and the backups.
func TestStartupSet(t *testing.T) {
	t.Parallel()

	serve, err := resolve(map[string]string{
		"GPSU_PUBLIC_URL": publicURL, "GPSU_LISTEN": "127.0.0.1:8090", "GPSU_TRUSTED_PROXIES": "10.0.0.0/8, 192.0.2.1,",
		"GPSU_METRICS_LISTEN": "127.0.0.1:9000", "GPSU_PPROF_LISTEN": ":6060", "GPSU_PPROF_API": "true",
		"GPSU_STORE_PATH": "/data/gpsu.db", "GPSU_BACKUP_DIR": "/backups",
	}, nil)
	require.NoError(t, err)

	assert.Equal(t, "127.0.0.1:8090", serve.API.Listen)
	assert.Equal(t, []string{"10.0.0.0/8", "192.0.2.1"}, serve.API.TrustedProxies)
	assert.Equal(t, "127.0.0.1:9000", serve.MetricsListen)
	assert.Equal(t, Profiling{Listen: ":6060", API: true}, serve.Profiling)
	assert.Equal(t, "/data/gpsu.db", serve.Store.Path)
	assert.Equal(t, Backups{Dir: "/backups"}, serve.Backups)
}

// TestStartupPostgres covers a PostgreSQL store. The URI is read from its
// file and trimmed. It is kept secret. The startup settings show only the
// file.
func TestStartupPostgres(t *testing.T) {
	t.Parallel()

	serve, err := resolve(map[string]string{
		"GPSU_PUBLIC_URL": publicURL, "GPSU_STORE_DRIVER": "postgres", "GPSU_STORE_URI_FILE": "/run/secrets/db/uri",
	}, map[string]string{"/run/secrets/db/uri": "postgres://gpsu:hunter2@gpsu-db-rw:5432/gpsu\n"})
	require.NoError(t, err)

	assert.Equal(t, store.DriverPostgres, serve.Store.Driver)
	assert.Equal(t, secret.Secret("postgres://gpsu:hunter2@gpsu-db-rw:5432/gpsu"), serve.Store.URI)
	assert.Empty(t, serve.Store.Path)
	assert.NotContains(t, serve.Store.URI.String(), "hunter2")
	assert.Contains(t, serve.Startup, Setting{Name: "GPSU_STORE_URI_FILE", Value: "/run/secrets/db/uri"})
}

// TestStartupFlags covers the startup settings' flags. Each has an
// environment variable of its own. Only the switches take no value.
func TestStartupFlags(t *testing.T) {
	t.Parallel()

	envs, flags := map[string]bool{}, map[string]bool{}

	for _, variable := range Variables() {
		assert.True(t, strings.HasPrefix(variable.Env, "GPSU_"), variable.Env)
		assert.False(t, envs[variable.Env], "%s is listed once", variable.Env)
		assert.False(t, flags[variable.Flag], "--%s is listed once", variable.Flag)
		assert.Equal(t, strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(variable.Env, "GPSU_"), "_", "-")),
			variable.Flag, "the flag matches its variable")

		envs[variable.Env], flags[variable.Flag] = true, true
	}

	assert.Len(t, Variables(), 27)
}

// TestRejectsBlankVariable covers a variable set to spaces. It takes its
// default.
func TestRejectsBlankVariable(t *testing.T) {
	t.Parallel()

	serve, err := resolve(map[string]string{"GPSU_PUBLIC_URL": publicURL, "GPSU_LISTEN": "  "}, nil)
	require.NoError(t, err)
	assert.Equal(t, DefaultAPIListen, serve.API.Listen)
}

// TestDevStack covers the development stack's compose file. The environment
// it gives gpsu resolves with the stack's seal key.
func TestDevStack(t *testing.T) {
	t.Parallel()

	compose, err := os.ReadFile(filepath.Join("..", "..", "..", "testing", "dev", "compose.yaml"))
	require.NoError(t, err)

	var file struct {
		// Services are the compose services.
		Services map[string]struct {
			// Environment is the service's environment.
			Environment map[string]string `yaml:"environment"`
		} `yaml:"services"`
	}

	require.NoError(t, yaml.Unmarshal(compose, &file))

	env := file.Services["gpsu"].Environment
	require.NotEmpty(t, env)

	serve, err := resolve(env, map[string]string{"/run/secrets/seal-key": strings.Repeat("k", 48)})
	require.NoError(t, err)
	assert.Equal(t, "http://127.0.0.1:8080", serve.API.PublicURL.String())
	assert.Len(t, serve.Seal, 1)
	assert.Equal(t, ":6060", serve.Profiling.Listen)
}
