// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package probe

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/probe"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/settings/flags"
)

// NewCommand returns the probe command.
//
// Parameters:
//   - ctx: cancellation and deadline for the probe.
//   - stdout: stream the report is written to.
//   - prober: logs in and reads the BMC.
//   - lookupEnv: reads the BMC environment variables.
//   - readFile: reads the password file.
//
// Returns:
//   - *cobra.Command: the probe command.
func NewCommand(
	ctx context.Context, stdout io.Writer, prober probe.Prober, lookupEnv config.LookupEnv, readFile config.ReadFile,
) *cobra.Command {
	bmcFlags := &flags.BMC{}

	command := &cobra.Command{
		Use:   "probe",
		Short: "Log in to a BMC and report what it is and what its sensors read",
		Long: `Log in to a BMC over IPMI-over-LAN and read its Device ID and every analog
sensor. Read its DCMI power reading too. Then log out.

The probe changes nothing on the BMC. Use it before you add a server to check
the address and the credentials. It also checks the cipher suites.

The report gives the number and the name of each sensor. It also gives the
sensor's entity. Use them in the server's sensor selectors.

The user needs the Administrator privilege level for IPMI over LAN. Dell's
fan commands require it.`,
		Example: `# Probe an iDRAC with the password in a file.
gpsu probe --host idrac.example --username gpsu --password-file /run/secrets/idrac

# The same with settings from the environment.
GPSU_BMC_HOST=idrac.example GPSU_BMC_USERNAME=gpsu GPSU_BMC_PASSWORD_FILE=/run/secrets/idrac gpsu probe`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, err := bmcFlags.Resolve(lookupEnv, readFile)
			if err != nil {
				return fmt.Errorf("probe: %w", err)
			}

			report, err := prober.Probe(ctx, cfg)
			if err != nil {
				return fmt.Errorf("probe %s: %w", cfg.Address, err)
			}

			return probe.Write(stdout, report)
		},
	}
	bmcFlags.Bind(command.Flags())

	return command
}
