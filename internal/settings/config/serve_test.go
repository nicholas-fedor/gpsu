// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
)

// TestLoadServeMinimal covers a file that sets only what has no default: the
// listener, suites, timeout, sensors, limits, and interval take their
// defaults.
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

	assert.Equal(t, Serve{
		MetricsListen: DefaultMetricsListen,
		Store: Store{
			Path: DefaultStorePath, RawRetention: DefaultRawRetention, RollupRetention: DefaultRollupRetention,
		},
		Targets: []Target{{
			Session: lanplus.Config{
				Address: "idrac.example", Username: "gpsu", Password: "hunter2", BMCKey: "",
				CipherSuites: []uint8{17, 3}, Timeout: DefaultTimeout, Retries: 0, Privilege: 0,
			},
			Control: control.Config{
				Name: "r730xd", Sensors: control.DefaultSensors(), Policy: legacy, Limits: DefaultLimits(),
				Interval: DefaultInterval, Observe: false,
			},
		}},
	}, serve)
}

// TestLoadServeFull covers every field a server can set, including a custom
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
    timeout: 5s
    interval: 30s
    observe: true
    sensors:
      cpus: [{number: 14}]
      inlet: {name: Ambient}
    limits:
      minPercent: 20
      handoffHold: 5m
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
	limits.MinPercent, limits.HandoffHold = 20, 5*time.Minute

	assert.Equal(t, "127.0.0.1:9000", serve.MetricsListen)
	assert.Equal(t, Store{Path: "/data/gpsu.db", RawRetention: 72 * time.Hour, RollupRetention: 8760 * time.Hour},
		serve.Store)
	assert.Equal(t, []uint8{3}, target.Session.CipherSuites)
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
// setting, so the process exits with code 2 before touching a BMC.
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
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := LoadServe("config.yaml", filesOf(map[string]string{"config.yaml": test.config, "password": "p"}))
			require.ErrorIs(t, err, ErrInvalidSetting)
		})
	}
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
