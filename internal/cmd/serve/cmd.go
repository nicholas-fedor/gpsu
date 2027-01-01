// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/serve"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/settings/flags"
)

// NewCommand returns the serve command.
//
// Parameters:
//   - ctx: ends the daemon on a signal such as SIGTERM.
//   - daemon: runs the controllers.
//   - lookupEnv: reads the environment.
//   - readFile: reads the files that hold secrets.
//
// Returns:
//   - *cobra.Command: the serve command.
func NewCommand(
	ctx context.Context, daemon serve.Daemon, lookupEnv config.LookupEnv, readFile config.ReadFile,
) *cobra.Command {
	serveFlags := &flags.Serve{}

	command := &cobra.Command{
		Use:   "serve",
		Short: "Control the fans of every server until stopped",
		Long: `Control the fans of every server in gpsu's database.

gpsu serves Prometheus metrics at /metrics. /healthz reports liveness.
/readyz reports readiness.

Fan control reads each server's temperatures every interval and picks a fan
speed from the server's policy. It sets that speed within the server's hard
limits.

When gpsu cannot read the sensors, it hands off the fans to the iDRAC. A
temperature past a limit runs the fans at their maximum. On SIGINT or SIGTERM,
gpsu hands off every server's fans to the iDRAC before it exits.

Each startup setting comes from its flag. Without the flag, it comes from its
GPSU_ environment variable. Without either, it has its default.

Every other setting lives in gpsu's database. Admins change it in the web UI
or through the API. The command line can change it too.

With --passive or a server set to passive, gpsu decides and records fan
speeds without sending any fan command. It can then run beside another fan
controller for comparison.`,
		Example: `# Run with the settings in the environment.
GPSU_PUBLIC_URL=https://gpsu.example.com GPSU_SEAL_KEY_FILE=/run/secrets/seal-key gpsu serve

# Run beside another fan controller without touching any fan.
gpsu serve --public-url http://127.0.0.1:8080 --passive`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, err := serveFlags.Resolve(lookupEnv, readFile)
			if err != nil {
				return fmt.Errorf("serve: %w", err)
			}

			err = daemon.Serve(ctx, &cfg)
			if err != nil {
				return fmt.Errorf("serve: %w", err)
			}

			return nil
		},
	}
	serveFlags.Bind(command.Flags())

	return command
}
