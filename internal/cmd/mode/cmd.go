// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package mode

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/mode"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/settings/flags"
)

// NewCommand returns the mode command.
//
// Parameters:
//   - ctx: cancellation for the request.
//   - stdout: stream the result is written to.
//   - changer: changes the mode.
//   - lookupEnv: reads the server and token variables.
//   - store: keeps the sign-in.
//
// Returns:
//   - *cobra.Command: the mode command.
func NewCommand(
	ctx context.Context, stdout io.Writer, changer mode.Changer, lookupEnv config.LookupEnv,
	store *credentials.Store,
) *cobra.Command {
	clientFlags, modeFlags := &flags.Client{}, &flags.Mode{}

	command := &cobra.Command{
		Use:   "mode SERVER idrac|fixed PERCENT|curve",
		Short: "Change who controls a server's fans",
		Long: `Change who controls a server's fans on a running gpsu.

idrac hands them off to the iDRAC. fixed holds a speed within the hard
limits. While a fixed speed holds, a temperature past a limit still runs the
fans at their maximum.

Both overrides last for --for. Without it they last as long as the admin's
default.

curve ends the override. The curve then sets the speed again.

--all hands off every server's fans to the iDRAC at once.`,
		Example: `# Hand off r730xd's fans to the iDRAC for 30 minutes.
gpsu mode r730xd idrac --for 30m

# Hold r730xd's fans at 40%.
gpsu mode r730xd fixed 40

# Let the curve set r730xd's fans again.
gpsu mode r730xd curve

# Hand off every server's fans to the iDRAC.
gpsu mode --all idrac`,
		Args: cobra.RangeArgs(1, 3), //nolint:mnd // A server, a mode, and a percent.
		RunE: func(_ *cobra.Command, args []string) error {
			request, err := modeFlags.Resolve(args)
			if err != nil {
				return fmt.Errorf("mode: %w", err)
			}

			cfg, err := clientFlags.Resolve(lookupEnv, store)
			if err != nil {
				return fmt.Errorf("mode: %w", err)
			}

			result, err := changer.Change(ctx, cfg, request)
			if err != nil {
				return fmt.Errorf("mode on %s: %w", cfg.Server, err)
			}

			return mode.Write(stdout, result)
		},
	}
	clientFlags.Bind(command.Flags())
	modeFlags.Bind(command.Flags())

	return command
}
