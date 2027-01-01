// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package handoff

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/handoff"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/settings/flags"
)

// NewCommand returns the handoff command.
//
// Parameters:
//   - ctx: cancellation and deadline for the handoff.
//   - stdout: stream the result is written to.
//   - handoffer: gives fan control back.
//   - lookupEnv: reads the BMC environment variables.
//   - readFile: reads the password file.
//
// Returns:
//   - *cobra.Command: the handoff command.
func NewCommand(
	ctx context.Context, stdout io.Writer, handoffer handoff.Handoffer,
	lookupEnv config.LookupEnv, readFile config.ReadFile,
) *cobra.Command {
	bmcFlags := &flags.BMC{}

	command := &cobra.Command{
		Use:   "handoff",
		Short: "Hand off a server's fans to the iDRAC",
		Long: `Hand off a server's fans to the iDRAC's own thermal algorithm.

This is the emergency stop. It logs in to the iDRAC on its own. It therefore
works while gpsu serve is stopped or broken.

The iDRAC runs the fans until gpsu serve takes them again.`,
		Example: `# Hand off the fans with the password in a file.
gpsu handoff --host idrac.example --username gpsu --password-file /run/secrets/idrac`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, err := bmcFlags.Resolve(lookupEnv, readFile)
			if err != nil {
				return fmt.Errorf("handoff: %w", err)
			}

			result, err := handoffer.Handoff(ctx, cfg)
			if err != nil {
				return fmt.Errorf("handoff %s: %w", cfg.Address, err)
			}

			return handoff.Write(stdout, result)
		},
	}
	bmcFlags.Bind(command.Flags())

	return command
}
