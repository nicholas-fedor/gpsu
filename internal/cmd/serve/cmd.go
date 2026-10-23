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
//   - readFile: reads the configuration and password files.
//
// Returns:
//   - *cobra.Command: the serve command.
func NewCommand(
	ctx context.Context, daemon serve.Daemon, lookupEnv config.LookupEnv, readFile config.ReadFile,
) *cobra.Command {
	serveFlags := &flags.Serve{}

	command := &cobra.Command{
		Use:   "serve",
		Short: "Control the fans of every configured server until stopped",
		Long: `Control the fans of every server in the configuration file. Serve
Prometheus metrics at /metrics, liveness at /healthz, and readiness at /readyz.

Each server's controller reads its temperatures every interval and picks a
fan speed from its policy. It sets that speed within the configured hard
limits. When it cannot read the sensors, it hands fan control back to the
iDRAC. A temperature past a limit runs the fans at their maximum. On SIGINT
or SIGTERM, every server is handed back to the iDRAC before gpsu exits.

With --observe or observe: true on a server, gpsu decides and records fan
speeds without sending any fan command. It can then run beside another fan
controller for comparison.`,
		Example: `# Run with /etc/gpsu/config.yaml.
gpsu serve

# Run another configuration without touching any fan.
gpsu serve --config ./config.yaml --observe`,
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
