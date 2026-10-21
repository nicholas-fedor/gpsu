// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package cmd

import (
	"io"

	"github.com/nicholas-fedor/gpsu/internal/cmd/options"
	"github.com/nicholas-fedor/gpsu/internal/cmd/probe"
)

// Dependencies are the process inputs the command tree needs.
//
// Service fields are contracts declared by the command packages that consume
// them, so each command depends on the narrowest interface it can use and
// this struct only collects them.
type Dependencies struct {
	// Stdout receives command output.
	Stdout io.Writer

	// Stderr receives diagnostics.
	Stderr io.Writer

	// Prober logs in to a BMC for the probe command.
	Prober probe.Prober

	// LookupEnv reads environment variables.
	LookupEnv options.LookupEnv

	// ReadFile reads files named by settings, such as a password file.
	ReadFile options.ReadFile

	// Version is the version string the version command reports.
	Version string
}
