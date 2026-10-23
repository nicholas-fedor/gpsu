// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// Serve is the resolved configuration of the serve command.
type Serve struct {
	// API is the API's configuration, or nil for no API.
	API *API

	// MetricsListen is the metrics and health listener's address.
	MetricsListen string

	// Seal are the keys that seal secrets in the database with the current
	// key first. It is nil without a key.
	Seal []Secret

	// Source is the configuration file's text as read. The file holds only
	// paths to secrets. It never holds a secret itself.
	Source string

	// Targets are the servers to control.
	Targets []Target

	// Profiling is where pprof is served. It is empty when pprof is off.
	Profiling Profiling

	// Vault is how to reach Vault, or nil when no secret is kept there.
	Vault *vault.Config

	// Notifications are where gpsu sends notifications, or nil for nowhere.
	Notifications *Notifications

	// Store is the database of samples and events.
	Store Store

	// Backups configures the backups.
	Backups Backups

	// Learning is how learning proposes curves.
	Learning Learning

	// LongestOverride is the longest an override may last.
	LongestOverride time.Duration
}

// Store is the resolved configuration of the database of samples and events.
type Store struct {
	// URIRef is the PostgreSQL URI's key in Vault. gpsu reads it when it
	// starts. It is nil when the URI came from a file.
	URIRef *vault.Ref
	// Driver is the database.
	Driver store.Driver

	// Path is the SQLite database file.
	Path string

	// URI is the PostgreSQL connection URI.
	URI secret.Secret

	// RawRetention is how long every tick's sample is kept.
	RawRetention time.Duration

	// RollupRetention is how long the five-minute summaries are kept.
	RollupRetention time.Duration
}

// Target is one server to control. It says how to reach its BMC and how to
// control it.
type Target struct {
	// PasswordRef is the BMC password's key in Vault. gpsu reads it when it
	// starts. It is nil when the password comes from a file.
	PasswordRef *vault.Ref
	// Session is how to log in to the BMC.
	Session lanplus.Config

	// Control is the controller's configuration.
	Control control.Config
}

// Environment variables of the serve command.
const (
	// EnvConfig names the configuration file.
	EnvConfig = "GPSU_CONFIG"
)

// Defaults of the serve command.
const (
	// DefaultConfigFile is the configuration file read when none is named.
	DefaultConfigFile = "/etc/gpsu/config.yaml"

	// DefaultMetricsListen is the metrics and health listener's address.
	DefaultMetricsListen = ":9465"

	// DefaultInterval is the time between control ticks. An iDRAC8 refreshes
	// its CPU temperatures and fan speeds every 5 seconds. A shorter interval
	// reads the same values again.
	DefaultInterval = 5 * time.Second

	// DefaultStorePath is the SQLite database file on the persistent volume.
	DefaultStorePath = "/var/lib/gpsu/gpsu.db"

	// DefaultRawRetention keeps every tick's sample for two weeks.
	DefaultRawRetention = 14 * 24 * time.Hour

	// DefaultRollupRetention keeps the five-minute summaries for 400 days.
	// That way a year can be compared with the one before.
	DefaultRollupRetention = 400 * 24 * time.Hour
)

// errObservePrivilege reports a server whose session cannot send fan
// commands but is not in observe mode.
var errObservePrivilege = errors.New("a privilege below administrator needs observe mode")

// LoadServe loads a configuration file and resolves its settings.
//
// Parameters:
//   - path: the configuration file.
//   - readFile: reads the configuration and password files.
//
// Returns:
//   - Serve: the resolved configuration.
//   - error: [ErrInvalidSetting] describing the first problem.
func LoadServe(path string, readFile ReadFile) (Serve, error) {
	data, err := readFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Serve{}, fmt.Errorf("%w: configuration file %s does not exist", ErrInvalidSetting, path)
	}

	if err != nil {
		return Serve{}, fmt.Errorf("%w: read configuration file: %w", ErrInvalidSetting, err)
	}

	var file File

	err = util.DecodeYAML(data, &file)
	if err != nil {
		return Serve{}, fmt.Errorf("%w: configuration file %s: %w", ErrInvalidSetting, path, err)
	}

	serve, err := file.Resolve(readFile)
	if err != nil {
		return Serve{}, fmt.Errorf("configuration file %s: %w", path, err)
	}

	serve.Source = string(data)

	return serve, nil
}

// Validate checks what the command-line flags can change. It runs once they
// apply. Fan commands need the administrator privilege. So a server with a
// lower one must run in observe mode.
//
// Returns:
//   - error: [ErrInvalidSetting] for a server below administrator that
//     controls its fans.
func (s *Serve) Validate() error {
	for i := range s.Targets {
		target := &s.Targets[i]

		privilege := target.Session.Privilege
		if privilege != 0 && privilege < ipmi.PrivilegeAdministrator && !target.Control.Observe {
			return fmt.Errorf("%w: servers %q: %w", ErrInvalidSetting, target.Control.Name, errObservePrivilege)
		}
	}

	return nil
}
