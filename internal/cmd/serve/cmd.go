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
		Long: `Control the fans of every server in gpsu's database. Serve Prometheus
metrics at /metrics, liveness at /healthz, and readiness at /readyz.

Each server's controller reads its temperatures every interval and picks a
fan speed from its policy. It sets that speed within the configured hard
limits. When it cannot read the sensors, it hands fan control back to the
iDRAC. A temperature past a limit runs the fans at their maximum. On SIGINT
or SIGTERM, every server is handed back to the iDRAC before gpsu exits.

Each startup setting comes from its flag, then its GPSU_ environment
variable, then its default. Every other setting lives in gpsu's database.
Admins change it in the web UI, the API, or the command line.

With --observe or a server set to observe, gpsu decides and records fan
speeds without sending any fan command. It can then run beside another fan
controller for comparison.`,
		Example: `# Run with the settings in the environment.
GPSU_PUBLIC_URL=https://gpsu.example.com GPSU_SEAL_KEY_FILE=/run/secrets/seal-key gpsu serve

# Run beside another fan controller without touching any fan.
gpsu serve --public-url http://127.0.0.1:8080 --observe`,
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
