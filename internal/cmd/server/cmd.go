// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/server"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/settings/flags"
)

// commandDeps are what every subcommand uses.
type commandDeps struct {
	// ctx cancels the requests.
	ctx context.Context //nolint:containedctx // Cobra's run functions take no context of their own.

	// stdout receives the results.
	stdout io.Writer

	// servers manages the servers.
	servers server.Servers

	// lookupEnv reads the server and token variables.
	lookupEnv config.LookupEnv

	// store keeps the sign-in.
	store *credentials.Store

	// clientFlags are the parent's --server flag.
	clientFlags *flags.Client
}

// NewCommand returns the server command.
//
// Parameters:
//   - ctx: cancellation for the requests.
//   - stdout: stream the results are written to.
//   - servers: manages the servers.
//   - lookupEnv: reads the server and token variables.
//   - store: keeps the sign-in.
//
// Returns:
//   - *cobra.Command: the server command.
func NewCommand(
	ctx context.Context, stdout io.Writer, servers server.Servers, lookupEnv config.LookupEnv,
	store *credentials.Store,
) *cobra.Command {
	deps := &commandDeps{
		ctx: ctx, stdout: stdout, servers: servers, lookupEnv: lookupEnv, store: store, clientFlags: &flags.Client{},
	}

	command := &cobra.Command{
		Use:   "server",
		Short: "Manage the servers gpsu controls",
		Long: `Manage the servers a running gpsu controls. gpsu keeps them in its database.
Each change takes effect at once.

Only admins manage servers.

A password is typed at a terminal or piped in. It never comes from a flag.

gpsu encrypts the password with the seal key. A server can name its password
in Vault instead.`,
		Example: `# Add r730xd. Type its iDRAC password when asked.
gpsu server add r730xd --host 192.0.2.10 --username gpsu --template quiet

# Pipe the password in instead.
gpsu server add r730xd --host 192.0.2.10 --username gpsu --template quiet < idrac-password

# List the servers. Then check what r730xd's BMC reads.
gpsu server list
gpsu server test r730xd

# Show every setting. Raise r730xd's slowest fan speed.
gpsu server show r730xd
gpsu server edit r730xd --min-percent 15

# Return it to the default.
gpsu server edit r730xd --min-percent default`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			err := command.Help()
			if err != nil {
				return fmt.Errorf("write help: %w", err)
			}

			return nil
		},
	}
	deps.clientFlags.Bind(command.PersistentFlags())

	command.AddCommand(list(deps), show(deps), add(deps), edit(deps), remove(deps), test(deps))

	return command
}

// config resolves the gpsu server and the token.
//
// Returns:
//   - client.Config: the server and the token.
//   - error: [config.ErrInvalidSetting] for a missing or invalid value.
func (d *commandDeps) config() (client.Config, error) {
	cfg, err := d.clientFlags.Resolve(d.lookupEnv, d.store)
	if err != nil {
		return client.Config{}, fmt.Errorf("server: %w", err)
	}

	return cfg, nil
}

// add returns the add subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func add(deps *commandDeps) *cobra.Command {
	serverFlags := &flags.Server{}

	command := &cobra.Command{
		Use:   "add NAME",
		Short: "Add a server and start its fan control",
		Long: `Add a server and start its fan control at once. A name has lowercase
letters, digits, dots, dashes, and underscores. It can't change later.

--host and --username are required. --template is required too. Every other
setting has a default.

Without --password-vault, gpsu asks for the BMC password.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			edits, err := serverFlags.Resolve()
			if err != nil {
				return fmt.Errorf("server add: %w", err)
			}

			cfg, err := deps.config()
			if err != nil {
				return err
			}

			added, err := deps.servers.Add(deps.ctx, cfg, args[0], &edits)
			if err != nil {
				return fmt.Errorf("server add %s: %w", args[0], err)
			}

			return server.WriteAdded(deps.stdout, &added)
		},
	}
	serverFlags.Bind(command.Flags())

	return command
}

// edit returns the edit subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func edit(deps *commandDeps) *cobra.Command {
	serverFlags := &flags.Server{}

	command := &cobra.Command{
		Use:   "edit NAME",
		Short: "Change a server's settings and restart its fan control",
		Long: `Change a server's settings and restart its fan control. gpsu hands off the
fans to the iDRAC first. Settings gpsu would refuse change nothing.

The flags change only what they name. A setting with a default returns to it
with the value default. The stored password stays unless --password asks for
a new one.

A sensor selector names a sensor by its number or its name. It can also name
the sensor's entity and instance. One example is "entity=3,instance=1".

gpsu server test lists each sensor with these fields.

--cpu-sensor replaces every CPU selector. Repeat it for several.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			edits, err := serverFlags.Resolve()
			if err != nil {
				return fmt.Errorf("server edit: %w", err)
			}

			cfg, err := deps.config()
			if err != nil {
				return err
			}

			changed, err := deps.servers.Edit(deps.ctx, cfg, args[0], &edits)
			if err != nil {
				return fmt.Errorf("server edit %s: %w", args[0], err)
			}

			return server.WriteChanged(deps.stdout, &changed)
		},
	}
	serverFlags.Bind(command.Flags())
	serverFlags.BindPassword(command.Flags())

	return command
}

// list returns the list subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func list(deps *commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the servers and whether each runs",
		Long: `List the servers gpsu keeps. A server that did not start shows why. That is
often a password in Vault gpsu cannot reach.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, err := deps.config()
			if err != nil {
				return err
			}

			servers, err := deps.servers.List(deps.ctx, cfg)
			if err != nil {
				return fmt.Errorf("server list: %w", err)
			}

			return server.WriteList(deps.stdout, servers)
		},
	}
}

// remove returns the remove subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func remove(deps *commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "remove NAME",
		Short: "Hand off a server's fans to the iDRAC and remove it",
		Long: `Stop a server's fan control and remove the server. gpsu hands off the fans
to the iDRAC first. The server is removed even when that fails.

gpsu then keeps trying until the iDRAC takes the fans or gpsu stops. It also
stops trying once another iDRAC answers at that address. gpsu then sends a
critical notification.

The server's readings stay until they age out. Its curve revisions stay in the
database.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := deps.config()
			if err != nil {
				return err
			}

			err = deps.servers.Remove(deps.ctx, cfg, args[0])
			if err != nil {
				return fmt.Errorf("server remove %s: %w", args[0], err)
			}

			return server.WriteRemoved(deps.stdout, args[0])
		},
	}
}

// show returns the show subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func show(deps *commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "show NAME",
		Short: "Show every setting of a server",
		Long: `Show every setting of a server. Each row is named after the flag that sets
it. A setting left at its default says so.

The password never shows.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := deps.config()
			if err != nil {
				return err
			}

			shown, err := deps.servers.Show(deps.ctx, cfg, args[0])
			if err != nil {
				return fmt.Errorf("server show %s: %w", args[0], err)
			}

			return server.WriteSettings(deps.stdout, &shown)
		},
	}
}

// test returns the test subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func test(deps *commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "test NAME",
		Short: "Read a server's BMC and show the sensors gpsu reads",
		Long: `Read a running server's BMC over the session gpsu already has open. It shows
the firmware and every sensor. The temperatures gpsu reads show their role.

A server that waits after a refused login says until when. gpsu does not
log in again before then.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := deps.config()
			if err != nil {
				return err
			}

			check, err := deps.servers.Test(deps.ctx, cfg, args[0])
			if err != nil {
				return fmt.Errorf("server test %s: %w", args[0], err)
			}

			return server.WriteCheck(deps.stdout, &check)
		},
	}
}
