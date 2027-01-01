// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package version

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/version"
)

// NewCommand returns the version command.
//
// Parameters:
//   - stdout: stream the version line is written to.
//
// Returns:
//   - *cobra.Command: the version command.
func NewCommand(stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version",
		Long: `Print the version of the installed binary.

The version is stamped into the binary at link time. A build that was never
stamped reports Go's module version instead. Examples are a pseudo-version
and (devel).

Such a version means the binary came from go install or a local build rather
than a release.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return version.Write(stdout)
		},
	}
}
