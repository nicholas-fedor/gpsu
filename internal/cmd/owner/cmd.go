// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package owner

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/owner"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/settings/flags"
)

// NewCommand returns the owner command.
//
// Parameters:
//   - ctx: cancellation for the reset.
//   - stdout: where the reset link goes.
//   - resetter: resets the owner.
//   - lookupEnv: reads the environment.
//   - readFile: reads the files that hold secrets.
//
// Returns:
//   - *cobra.Command: the command.
func NewCommand(
	ctx context.Context, stdout io.Writer, resetter owner.Resetter, lookupEnv config.LookupEnv,
	readFile config.ReadFile,
) *cobra.Command {
	command := &cobra.Command{
		Use:   "owner",
		Short: "Manage the admin who owns gpsu",
		Args:  cobra.NoArgs,
	}

	serveFlags := &flags.Serve{}

	reset := &cobra.Command{
		Use:   "reset",
		Short: "Give the owner back their access",
		Long: `Give gpsu's owner back their access. It enables the owner's account and gives
it the admin role.

It removes the owner's authenticator app and passkeys. It also removes their
recovery codes. The owner adds a new second factor at their next sign-in.

It prints a one-time link that sets a new password. The link works for 24
hours. Using it ends the owner's other logins and tokens.

Run it on gpsu's host with the startup settings gpsu serve uses. gpsu serve can
keep running.

The command changes only a database gpsu serve set up. It never creates or
upgrades one.

Without an owner, set one up with the setup code in gpsu's log.`,
		Example: `  GPSU_PUBLIC_URL=https://gpsu.example.com GPSU_SEAL_KEY_FILE=/run/secrets/seal-key gpsu owner reset`,
		Args:    cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, err := serveFlags.Resolve(lookupEnv, readFile)
			if err != nil {
				return fmt.Errorf("owner reset: %w", err)
			}

			result, err := resetter.ResetOwner(ctx, &cfg)
			if err != nil {
				return fmt.Errorf("owner reset: %w", err)
			}

			return owner.WriteReset(stdout, &result)
		},
	}
	serveFlags.BindStartup(reset.Flags())

	command.AddCommand(reset)

	return command
}
