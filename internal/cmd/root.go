// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package cmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	curveCmd "github.com/nicholas-fedor/gpsu/internal/cmd/curve"
	"github.com/nicholas-fedor/gpsu/internal/cmd/handoff"
	loginCmd "github.com/nicholas-fedor/gpsu/internal/cmd/login"
	logoutCmd "github.com/nicholas-fedor/gpsu/internal/cmd/logout"
	modeCmd "github.com/nicholas-fedor/gpsu/internal/cmd/mode"
	ownerCmd "github.com/nicholas-fedor/gpsu/internal/cmd/owner"
	passwordCmd "github.com/nicholas-fedor/gpsu/internal/cmd/password"
	probeCmd "github.com/nicholas-fedor/gpsu/internal/cmd/probe"
	providerCmd "github.com/nicholas-fedor/gpsu/internal/cmd/provider"
	serveCmd "github.com/nicholas-fedor/gpsu/internal/cmd/serve"
	serverCmd "github.com/nicholas-fedor/gpsu/internal/cmd/server"
	statusCmd "github.com/nicholas-fedor/gpsu/internal/cmd/status"
	versionCmd "github.com/nicholas-fedor/gpsu/internal/cmd/version"
	"github.com/nicholas-fedor/gpsu/internal/version"
)

// NewRoot returns the gpsu command tree wired to deps.
//
// SilenceUsage and SilenceErrors are set so the caller owns usage and error
// text. Cobra honors the root values for every subcommand. Every command uses
// RunE and returns errors instead of exiting.
//
// Each subcommand lives in its own package under internal/cmd and exposes a
// single constructor. The tree is assembled here and nowhere else.
//
// Parameters:
//   - ctx: cancellation and deadline for every subcommand.
//   - deps: process dependencies including streams.
//
// Returns:
//   - *cobra.Command: the root command.
func NewRoot(ctx context.Context, deps Dependencies) *cobra.Command {
	root := &cobra.Command{
		Use:   version.Name,
		Short: "Fan control for Dell PowerEdge servers over IPMI",
		Long: `gpsu keeps Dell PowerEdge servers quiet by setting their fan speed from
their own temperature sensors. It talks to each server's iDRAC over
IPMI-over-LAN. It runs in a container or anywhere else that can reach the
iDRAC.

When gpsu cannot read the sensors, it hands fan control back to the iDRAC.
A temperature past a configured limit runs the fans at their maximum.`,
		Example: `# Give fan control back to the iDRAC at once.
gpsu handoff --host idrac.example --username gpsu --password-file /run/secrets/idrac

# Log in to an iDRAC and report what it is.
gpsu probe --host idrac.example --username gpsu --password-file /run/secrets/idrac

# Control the fans of every server in /etc/gpsu/config.yaml.
gpsu serve

# Sign in to a running gpsu. Then show who controls each server's fans.
gpsu login --server https://gpsu.example
gpsu status

# Hand r730xd's fans to the iDRAC for 30 minutes.
gpsu mode r730xd idrac --for 30m

# Report the build metadata of the installed binary.
gpsu version`,
		Args: cobra.NoArgs,
		RunE: runHelp,
	}
	silence(root)

	root.AddCommand(curveCmd.NewCommand(ctx, deps.Stdout, deps.Curves, deps.LookupEnv, deps.Credentials))
	root.AddCommand(handoff.NewCommand(ctx, deps.Stdout, deps.Handoffer, deps.LookupEnv, deps.ReadFile))
	root.AddCommand(loginCmd.NewCommand(ctx, deps.Stdout, deps.Stderr, deps.Loginer, deps.LookupEnv, deps.Credentials))
	root.AddCommand(logoutCmd.NewCommand(deps.Stdout, deps.Loginer))
	root.AddCommand(modeCmd.NewCommand(ctx, deps.Stdout, deps.Changer, deps.LookupEnv, deps.Credentials))
	root.AddCommand(ownerCmd.NewCommand(ctx, deps.Stdout, deps.Owner, deps.LookupEnv, deps.ReadFile))
	root.AddCommand(passwordCmd.NewCommand(deps.Stdout, deps.Hasher))
	root.AddCommand(providerCmd.NewCommand(ctx, deps.Stdout, deps.Providers, deps.LookupEnv, deps.Credentials))
	root.AddCommand(probeCmd.NewCommand(ctx, deps.Stdout, deps.Prober, deps.LookupEnv, deps.ReadFile))
	root.AddCommand(serveCmd.NewCommand(ctx, deps.Daemon, deps.LookupEnv, deps.ReadFile))
	root.AddCommand(serverCmd.NewCommand(ctx, deps.Stdout, deps.Servers, deps.LookupEnv, deps.Credentials))
	root.AddCommand(statusCmd.NewCommand(ctx, deps.Stdout, deps.Reporter, deps.LookupEnv, deps.Credentials))
	root.AddCommand(versionCmd.NewCommand(deps.Stdout))

	return root
}

// DocRoot returns the command tree for documentation generation.
//
// The documentation generator reads command metadata only. The tree therefore
// carries no dependencies. Every run function is closed over but never
// invoked. Building the real tree here keeps the documented surface identical
// to the shipped one.
//
// Parameters:
//   - ctx: context for the tree. The generator never executes it.
//
// Returns:
//   - *cobra.Command: the root command. It is safe to introspect.
func DocRoot(ctx context.Context) *cobra.Command {
	return NewRoot(ctx, Dependencies{
		Stdout:      nil,
		Stderr:      nil,
		Prober:      nil,
		Hasher:      nil,
		Handoffer:   nil,
		Daemon:      nil,
		Owner:       nil,
		Providers:   nil,
		Reporter:    nil,
		Credentials: nil,
		Loginer:     nil,
		Changer:     nil,
		Curves:      nil,
		Servers:     nil,
		LookupEnv:   nil,
		ReadFile:    nil,
	})
}

// runHelp writes command help when no subcommand is given.
//
// Parameters:
//   - command: root command whose help text is written.
//   - args: unused positional arguments.
//
// Returns:
//   - error: non-nil when help cannot be written.
func runHelp(command *cobra.Command, _ []string) error {
	err := command.Help()
	if err != nil {
		return fmt.Errorf("write help: %w", err)
	}

	return nil
}

// silence stops cobra from printing usage or errors on failure.
//
// Cobra checks the root value for every subcommand. This is therefore set
// once.
//
// Parameters:
//   - command: command that should stay quiet on error.
func silence(command *cobra.Command) {
	command.SilenceUsage = true
	command.SilenceErrors = true
}
