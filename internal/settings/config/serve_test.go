// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// TestLoadServeMinimal covers a file that sets only what has no default. The
// rest take their defaults. These include the listener, suites, and limits.
// The file's text is kept without the secrets it points to.
func TestLoadServeMinimal(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("/etc/gpsu/config.yaml", filesOf(map[string]string{
		"/etc/gpsu/config.yaml": `servers:
  - name: r730xd
    host: idrac.example
    username: gpsu
    passwordFile: /run/secrets/idrac
    template: r730xd-legacy
`,
		"/run/secrets/idrac": "hunter2\n",
	}))
	require.NoError(t, err)

	legacy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	assert.Contains(t, serve.Source, "passwordFile: /run/secrets/idrac", "the source keeps the file as written")
	assert.NotContains(t, serve.Source, "hunter2", "the source never holds a secret")

	serve.Source = ""

	require.Len(t, serve.Targets, 1)
	assert.Equal(t, secret.Secret("hunter2"), resolved(t, serve.Targets[0].Session.Password))

	serve.Targets[0].Session.Password = nil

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
		Targets: []Target{{
			Session: lanplus.Config{
				Address: "idrac.example", Username: "gpsu", Password: nil, BMCKey: "",
				CipherSuites: []uint8{17, 3}, Timeout: DefaultTimeout, Retries: 0, Privilege: ipmi.PrivilegeAdministrator,
			},
			Control: control.Config{
				Name: "r730xd", Sensors: control.DefaultSensors(), Policy: legacy, Limits: DefaultLimits(),
				Interval: DefaultInterval, Observe: false,
			},
		}},
	}, serve)
}

// TestLoadServeFull covers every field a server can set. These include a custom
// policy, custom sensors, and partial limit overrides.
func TestLoadServeFull(t *testing.T) {
	t.Parallel()

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{
		"config.yaml": `metrics:
  listen: 127.0.0.1:9000
store:
  path: /data/gpsu.db
  rawRetention: 72h
  rollupRetention: 8760h
servers:
  - name: lab
    host: 192.0.2.10:6230
    username: admin
    passwordFile: password
    cipherSuites: [3]
    privilege: User
    timeout: 5s
    interval: 30s
    observe: true
    sensors:
      cpus: [{number: 14}]
      inlet: {name: Ambient}
    limits:
      minPercent: 20
      handoffHold: 5m
      handoffAfter: 0s
    policy:
      aggregate: average
      handoffControlTemp: 80
      curve:
        - {temp: 40, percent: 20}
        - {temp: 70, percent: 60}
`,
		"password": "secret",
	}))
	require.NoError(t, err)
	require.Len(t, serve.Targets, 1)

	target := serve.Targets[0]
	number := uint8(14)
	limits := DefaultLimits()
	limits.MinPercent, limits.HandoffHold, limits.HandoffAfter = 20, 5*time.Minute, 0

	assert.Equal(t, "127.0.0.1:9000", serve.MetricsListen)
	assert.Equal(t, Store{
		Driver: store.DriverSQLite, Path: "/data/gpsu.db", URI: "",
		RawRetention: 72 * time.Hour, RollupRetention: 8760 * time.Hour,
	}, serve.Store)
	assert.Equal(t, []uint8{3}, target.Session.CipherSuites)
	assert.Equal(t, ipmi.PrivilegeUser, target.Session.Privilege)
	require.NoError(t, serve.Validate(), "a user-level session suits observe mode")
	assert.Equal(t, 5*time.Second, target.Session.Timeout)
	assert.Equal(t, 30*time.Second, target.Control.Interval)
	assert.True(t, target.Control.Observe)
	assert.Equal(t, limits, target.Control.Limits)
	assert.Equal(t, control.Sensors{
		CPUs:    []control.Selector{{Number: &number, Entity: nil, Instance: nil, Name: ""}},
		Inlet:   control.Selector{Number: nil, Entity: nil, Instance: nil, Name: "Ambient"},
		Exhaust: control.Selector{Number: nil, Entity: nil, Instance: nil, Name: ""},
	}, target.Control.Sensors)
	assert.Equal(t, control.AggregateAverage, target.Control.Policy.Aggregate)
}

// TestLoadServeRejects covers each invalid file. Every one is an invalid
// setting. The process then exits with code 2 before touching a BMC.
func TestLoadServeRejects(t *testing.T) {
	t.Parallel()

	const server = `
  - name: r730xd
    host: idrac.example
    username: gpsu
    passwordFile: password
    template: balanced
`

	tests := []struct {
		name   string
		config string
	}{
		{name: "no servers", config: "servers: []\n"},
		{name: "query in store path", config: "store: {path: 'gpsu.db?mode=ro'}\nservers:" + server},
		{name: "zero retention", config: "store: {rawRetention: 0s}\nservers:" + server},
		{name: "unknown driver", config: "store: {driver: mysql}\nservers:" + server},
		{name: "sqlite with a URI file", config: "store: {uriFile: password}\nservers:" + server},
		{name: "postgres without a URI file", config: "store: {driver: postgres}\nservers:" + server},
		{name: "postgres with a path", config: "store: {driver: postgres, path: x, uriFile: password}\nservers:" + server},
		{name: "missing URI file", config: "store: {driver: postgres, uriFile: missing}\nservers:" + server},
		{name: "empty URI file", config: "store: {driver: postgres, uriFile: empty}\nservers:" + server},
		{name: "unknown key", config: "servers:" + server + "    color: blue\n"},
		{name: "duplicate name", config: "servers:" + server + server},
		{name: "no name", config: "servers:\n  - {host: h, username: u, passwordFile: password, template: quiet}\n"},
		{name: "no host", config: "servers:\n  - {name: n, username: u, passwordFile: password, template: quiet}\n"},
		{name: "no user", config: "servers:\n  - {name: n, host: h, passwordFile: password, template: quiet}\n"},
		{name: "no password file", config: "servers:\n  - {name: n, host: h, username: u, template: quiet}\n"},
		{name: "missing password file", config: "servers:\n  - {name: n, host: h, username: u, passwordFile: x, template: quiet}\n"},
		{name: "no policy", config: "servers:\n  - {name: n, host: h, username: u, passwordFile: password}\n"},
		{name: "template and policy", config: "servers:" + server + "    policy: {curve: [{temp: 1, percent: 1}]}\n"},
		{name: "unknown template", config: "servers:\n  - {name: n, host: h, username: u, passwordFile: password, template: loud}\n"},
		{name: "invalid policy", config: "servers:\n  - {name: n, host: h, username: u, passwordFile: password, policy: {}}\n"},
		{name: "unsupported suite", config: "servers:" + server + "    cipherSuites: [1]\n"},
		{name: "zero timeout", config: "servers:" + server + "    timeout: 0s\n"},
		{name: "integer interval", config: "servers:" + server + "    interval: 10\n"},
		{name: "negative interval", config: "servers:" + server + "    interval: -1s\n"},
		{name: "invalid limits", config: "servers:" + server + "    limits: {minPercent: 90, maxPercent: 50}\n"},
		{name: "inlet required", config: "servers:" + server + "    sensors: {cpus: [{entity: 3}]}\n"},
		{name: "invalid sensors", config: "servers:" + server + "    sensors: {cpus: [], inlet: {name: x}}\n"},
		{name: "profiling without an API", config: "profiling: {api: true}\nservers:" + server},
		{name: "unknown privilege", config: "servers:" + server + "    privilege: root\n"},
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
servers:
  - {name: r730xd, host: h, username: u, passwordFile: password, template: quiet}
`,
		"/run/secrets/db/uri": "postgres://gpsu:hunter2@gpsu-db-rw:5432/gpsu\n",
		"password":            "p",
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

// TestServeValidate covers the privilege check. A session below administrator
// cannot send fan commands. It needs observe mode. A zero privilege is
// lanplus's default of administrator.
func TestServeValidate(t *testing.T) {
	t.Parallel()

	target := func(privilege ipmi.Privilege, observe bool) Target {
		return Target{
			Session: lanplus.Config{
				Address: "idrac", Username: "gpsu", Password: nil, BMCKey: "", CipherSuites: nil, Timeout: 0,
				Retries: 0, Privilege: privilege,
			},
			Control: control.Config{
				Name: "r730xd", Sensors: control.Sensors{}, Policy: control.Policy{}, Limits: control.Limits{},
				Interval: 0, Observe: observe,
			},
		}
	}

	for _, valid := range []Target{
		target(0, false), target(ipmi.PrivilegeAdministrator, false), target(ipmi.PrivilegeUser, true),
		target(ipmi.PrivilegeOperator, true),
	} {
		require.NoError(t, (&Serve{Targets: []Target{valid}}).Validate())
	}

	for _, invalid := range []Target{target(ipmi.PrivilegeUser, false), target(ipmi.PrivilegeOperator, false)} {
		require.ErrorIs(t, (&Serve{Targets: []Target{invalid}}).Validate(), ErrInvalidSetting)
	}
}

// TestDevExample covers the development stack's example configuration. It
// loads and passes validation. The stack then starts from it. Its web UI signs
// in to a local admin.
func TestDevExample(t *testing.T) {
	t.Parallel()

	example, err := os.ReadFile(filepath.Join("..", "..", "..", "build", "docker", "dev", "gpsu.example.yaml"))
	require.NoError(t, err)

	serve, err := LoadServe("config.yaml", filesOf(map[string]string{
		"config.yaml": string(example), "/run/secrets/idrac-password": "p",
		"/run/secrets/admin-password-hash": adminHash,
	}))
	require.NoError(t, err)
	require.NoError(t, serve.Validate())
	require.NotNil(t, serve.API)
	assert.Nil(t, serve.API.Auth, "the stack signs in to a local account only")
	require.NotNil(t, serve.API.Local)
	assert.Equal(t, "admin", serve.API.Local.Users[0].Username)
	require.Len(t, serve.Targets, 1)
	assert.True(t, serve.Targets[0].Control.Observe)
	assert.Equal(t, ipmi.PrivilegeUser, serve.Targets[0].Session.Privilege)
	assert.Equal(t, ":6060", serve.Profiling.Listen)
}

// TestLoadServeHysteresis covers a server's hysteresis over its template's.
// A negative one is refused.
func TestLoadServeHysteresis(t *testing.T) {
	t.Parallel()

	load := func(hysteresis string) (Serve, error) {
		return LoadServe("/etc/gpsu/config.yaml", filesOf(map[string]string{
			"/etc/gpsu/config.yaml": `servers:
  - name: r730xd
    host: idrac.example
    username: gpsu
    passwordFile: /run/secrets/idrac
    template: r730xd-legacy
    hysteresis: ` + hysteresis + `
`,
			"/run/secrets/idrac": "hunter2\n",
		}))
	}

	serve, err := load("1")
	require.NoError(t, err)
	require.Len(t, serve.Targets, 1)
	assert.InDelta(t, 1, serve.Targets[0].Control.Policy.Hysteresis, 0)

	_, err = load("-1")
	require.ErrorIs(t, err, ErrInvalidSetting)
}
