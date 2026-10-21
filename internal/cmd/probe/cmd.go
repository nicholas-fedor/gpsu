// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package probe

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/cmd/options"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/probe"
)

// Prober logs in to a BMC and describes it.
type Prober interface {
	// Probe opens a session, reads what the BMC reports, and closes the
	// session.
	//
	// Parameters:
	//   - ctx: cancellation and deadline.
	//   - cfg: the BMC to probe and how to log in.
	//
	// Returns:
	//   - probe.Report: what the BMC reported.
	//   - error: a login or read failure.
	Probe(ctx context.Context, cfg lanplus.Config) (probe.Report, error)
}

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
	ctx context.Context, stdout io.Writer, prober Prober, lookupEnv options.LookupEnv, readFile options.ReadFile,
) *cobra.Command {
	var flags options.BMCFlags

	command := &cobra.Command{
		Use:   "probe",
		Short: "Log in to a BMC and report what it is and what its sensors read",
		Long: `Log in to a BMC over IPMI-over-LAN, read its Device ID, every analog sensor,
and its DCMI power reading, and log out.

The probe changes nothing on the BMC. Use it to check the address,
credentials, and cipher suites before running the controller, and to find the
sensor numbers, names, and entities to select in the configuration. The user
needs the Administrator privilege level for IPMI over LAN, as Dell's fan
commands require it.`,
		Example: `# Probe an iDRAC with the password in a file.
gpsu probe --host idrac.example --username gpsu --password-file /run/secrets/idrac

# The same, with settings from the environment.
GPSU_BMC_HOST=idrac.example GPSU_BMC_USERNAME=gpsu GPSU_BMC_PASSWORD_FILE=/run/secrets/idrac gpsu probe`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			cfg, err := options.ResolveBMC(command.Flags(), lookupEnv, readFile)
			if err != nil {
				return fmt.Errorf("probe: %w", err)
			}

			report, err := prober.Probe(ctx, cfg)
			if err != nil {
				return fmt.Errorf("probe %s: %w", cfg.Address, err)
			}

			return options.WriteString(stdout, probe.Render(report))
		},
	}
	options.BindBMC(command, &flags)

	return command
}
