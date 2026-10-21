// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package cmd

import "io"

// Dependencies are the process inputs the command tree needs.
type Dependencies struct {
	// Stdout receives command output.
	Stdout io.Writer

	// Stderr receives diagnostics.
	Stderr io.Writer

	// Version is the version string the version command reports.
	Version string
}
