// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package cmd

import (
	"io"

	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/curve"
	"github.com/nicholas-fedor/gpsu/internal/client/login"
	"github.com/nicholas-fedor/gpsu/internal/client/mode"
	providerClient "github.com/nicholas-fedor/gpsu/internal/client/provider"
	serverClient "github.com/nicholas-fedor/gpsu/internal/client/server"
	"github.com/nicholas-fedor/gpsu/internal/client/status"
	"github.com/nicholas-fedor/gpsu/internal/handoff"
	"github.com/nicholas-fedor/gpsu/internal/owner"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/probe"
	"github.com/nicholas-fedor/gpsu/internal/serve"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// Dependencies are the process inputs the command tree needs.
//
// Service fields are the interfaces the domain packages export for their use
// cases. The command packages then hold only command definitions. This
// struct only collects them.
type Dependencies struct {
	// Stdout receives command output.
	Stdout io.Writer

	// Stderr receives diagnostics.
	Stderr io.Writer

	// Prober logs in to a BMC for the probe command.
	Prober probe.Prober

	// Handoffer gives fan control back to a BMC for the handoff command.
	Handoffer handoff.Handoffer

	// Daemon runs the controllers for the serve command.
	Daemon serve.Daemon

	// Owner resets gpsu's owner for the owner command.
	Owner owner.Resetter

	// Providers manages the identity provider for the provider command.
	Providers providerClient.Providers

	// Reporter reads a running gpsu's servers for the status command.
	Reporter status.Reporter

	// Credentials keeps the command line's sign-in to a gpsu server.
	Credentials *credentials.Store

	// Loginer signs the command line in and out for the login and logout
	// commands.
	Loginer login.Loginer

	// Changer changes who controls a server's fans for the mode command.
	Changer mode.Changer

	// Curves reads and changes a server's curve for the curve command.
	Curves curve.Curves

	// Servers manages the servers for the server command.
	Servers serverClient.Servers

	// Hasher hashes a password for the password hash command.
	Hasher password.Hasher

	// LookupEnv reads environment variables.
	LookupEnv config.LookupEnv

	// ReadFile reads files named by settings such as a password file.
	ReadFile config.ReadFile
}
