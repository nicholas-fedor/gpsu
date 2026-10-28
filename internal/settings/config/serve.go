// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// Serve is the resolved configuration of the serve command.
type Serve struct {
	// API is the API's and the web UI's configuration.
	API API

	// Vault is how to reach Vault, or nil when no secret is kept there.
	Vault *vault.Config

	// Store is the database of samples and events.
	Store Store

	// MetricsListen is the metrics and health listener's address.
	MetricsListen string

	// Startup are the startup settings gpsu started with. Secrets show only
	// as files or keys in Vault.
	Startup []Setting

	// Backups configures the backups.
	Backups Backups

	// Seal are the keys that seal secrets in the database with the current
	// key first. It is nil without a key.
	Seal []Secret

	// Profiling is where pprof is served. It is empty when pprof is off.
	Profiling Profiling

	// Passive puts every server in passive mode whatever its own setting says. No fan
	// command is sent.
	Passive bool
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
}

// Target is one server to control. It says how to reach its BMC and how to
// control it.
type Target struct {
	// Session is how to log in to the BMC.
	Session lanplus.Config

	// Control is the controller's configuration.
	Control control.Config
}

// Defaults of the serve command.
const (
	// DefaultMetricsListen is the metrics and health listener's address.
	DefaultMetricsListen = ":9465"

	// DefaultInterval is the time between control ticks. An iDRAC8 refreshes
	// its CPU temperatures and fan speeds every 5 seconds. A shorter interval
	// reads the same values again.
	DefaultInterval = 5 * time.Second

	// DefaultStorePath is the SQLite database file on the persistent volume.
	DefaultStorePath = "/var/lib/gpsu/gpsu.db"
)

// errPassivePrivilege reports a server whose session cannot send fan
// commands but is not in passive mode.
var errPassivePrivilege = errors.New("a privilege below administrator needs passive mode")
