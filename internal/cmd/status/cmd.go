// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/status"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/settings/flags"
)

// NewCommand returns the status command.
//
// Parameters:
//   - ctx: cancellation for the request.
//   - stdout: stream the table is written to.
//   - reporter: reads the servers.
//   - lookupEnv: reads the server and token variables.
//   - store: keeps the sign-in.
//
// Returns:
//   - *cobra.Command: the status command.
func NewCommand(
	ctx context.Context, stdout io.Writer, reporter status.Reporter, lookupEnv config.LookupEnv,
	store *credentials.Store,
) *cobra.Command {
	clientFlags := &flags.Client{}

	command := &cobra.Command{
		Use:   "status",
		Short: "Show who controls each server's fans and their latest readings",
		Long: `Ask a running gpsu server who controls each server's fans.

The table shows the hottest CPU and inlet temperatures. It also shows the mean
fan speed and the power. AGE is the time since the server's latest reading.

The request authenticates as the user gpsu login signed in. A personal API
token in $GPSU_TOKEN takes its place. Create one on the My account page.`,
		Example: `# Show the servers of the gpsu you signed in to.
gpsu status

# Show the servers of gpsu.example with a personal API token.
GPSU_TOKEN=gpsu_... gpsu status --server https://gpsu.example`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, err := clientFlags.Resolve(lookupEnv, store)
			if err != nil {
				return fmt.Errorf("status: %w", err)
			}

			report, err := reporter.Report(ctx, cfg)
			if err != nil {
				return fmt.Errorf("status of %s: %w", cfg.Server, err)
			}

			return status.Write(stdout, report)
		},
	}
	clientFlags.Bind(command.Flags())

	return command
}
