// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package curve

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/curve"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/settings/flags"
)

// commandDeps are what every subcommand uses.
type commandDeps struct {
	// ctx cancels the requests.
	ctx context.Context //nolint:containedctx // Cobra's run functions take no context of their own.

	// stdout receives the results.
	stdout io.Writer

	// curves reads and changes the curves.
	curves curve.Curves

	// lookupEnv reads the server and token variables.
	lookupEnv config.LookupEnv

	// store keeps the sign-in.
	store *credentials.Store

	// clientFlags are the parent's --server flag.
	clientFlags *flags.Client
}

// NewCommand returns the curve command.
//
// Parameters:
//   - ctx: cancellation for the requests.
//   - stdout: stream the results are written to.
//   - curves: reads and changes the curves.
//   - lookupEnv: reads the server and token variables.
//   - store: keeps the sign-in.
//
// Returns:
//   - *cobra.Command: the curve command.
func NewCommand(
	ctx context.Context, stdout io.Writer, curves curve.Curves, lookupEnv config.LookupEnv,
	store *credentials.Store,
) *cobra.Command {
	deps := &commandDeps{
		ctx: ctx, stdout: stdout, curves: curves, lookupEnv: lookupEnv, store: store, clientFlags: &flags.Client{},
	}

	command := &cobra.Command{
		Use:   "curve",
		Short: "Read and change a server's curve",
		Long: `Read and change the curve a server runs on a running gpsu. Every change is a
revision. Each server starts with its template curve.

Only admins change curves. The hard limits govern every speed a curve gives.`,
		Example: `# Show the curve r730xd runs. Then show its history.
gpsu curve show r730xd
gpsu curve history r730xd

# Export the curve. Edit it and save it as a new revision.
gpsu curve export r730xd > curve.yaml
gpsu curve import r730xd curve.yaml --reason "quieter at idle"

# Go back to revision 3. Then go back to the template curve.
gpsu curve rollback r730xd 3
gpsu curve rollback r730xd configured`,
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

	command.AddCommand(show(deps), history(deps), export(deps), importCurve(deps), rollback(deps), pin(deps),
		unpin(deps), learn(deps), unlearn(deps))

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
		return client.Config{}, fmt.Errorf("curve: %w", err)
	}

	return cfg, nil
}

// export returns the export subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func export(deps *commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "export SERVER",
		Short: "Write the curve a server runs as YAML",
		Long: `Write the curve a server runs as YAML under a curve key. Each point has a
temp and a percent. The import subcommand reads it back.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := deps.config()
			if err != nil {
				return err
			}

			view, err := deps.curves.Show(deps.ctx, cfg, args[0])
			if err != nil {
				return fmt.Errorf("curve of %s: %w", args[0], err)
			}

			return curve.WriteYAML(deps.stdout, view.Active)
		},
	}
}

// history returns the history subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func history(deps *commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "history SERVER",
		Short: "List a server's curve revisions newest first",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := deps.config()
			if err != nil {
				return err
			}

			view, err := deps.curves.Show(deps.ctx, cfg, args[0])
			if err != nil {
				return fmt.Errorf("curve of %s: %w", args[0], err)
			}

			return curve.WriteHistory(deps.stdout, args[0], &view)
		},
	}
}

// importCurve returns the import subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func importCurve(deps *commandDeps) *cobra.Command {
	var reason string

	command := &cobra.Command{
		Use:   "import SERVER FILE",
		Short: "Save a YAML curve as a server's new revision and run it",
		Long: `Save the curve in a YAML file as a server's new revision and run it at once.
The file has the form the export subcommand writes.

A curve the server's policy cannot run is refused. Nothing changes.`,
		Args: cobra.ExactArgs(2), //nolint:mnd // A server and a file.
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := deps.config()
			if err != nil {
				return err
			}

			revision, err := deps.curves.Import(deps.ctx, cfg, args[0], args[1], reason)
			if err != nil {
				return fmt.Errorf("curve of %s: %w", args[0], err)
			}

			return curve.WriteSaved(deps.stdout, args[0], &revision)
		},
	}
	command.Flags().StringVar(&reason, "reason", "", "the reason the history records for the change")

	return command
}

// learn returns the learn subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func learn(deps *commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "learn SERVER",
		Short: "Let gpsu propose revisions of a server's curve from its readings",
		Long: `Let gpsu propose revisions of a server's curve from its readings. Learning
needs readings from while gpsu drove the fans. Passive mode therefore teaches
it nothing.

A pinned curve stays as it is.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := deps.config()
			if err != nil {
				return err
			}

			err = deps.curves.Learn(deps.ctx, cfg, args[0])
			if err != nil {
				return fmt.Errorf("curve of %s: %w", args[0], err)
			}

			return curve.WriteLearning(deps.stdout, args[0])
		},
	}
}

// pin returns the pin subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func pin(deps *commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "pin SERVER",
		Short: "Pin a server's curve so learning can't change it",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := deps.config()
			if err != nil {
				return err
			}

			err = deps.curves.Pin(deps.ctx, cfg, args[0])
			if err != nil {
				return fmt.Errorf("curve of %s: %w", args[0], err)
			}

			return curve.WritePinned(deps.stdout, args[0])
		},
	}
}

// rollback returns the rollback subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func rollback(deps *commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "rollback SERVER REVISION|configured",
		Short: "Run an earlier revision of a server's curve or its template curve",
		Long: `Run an earlier revision of a server's curve. Give "configured" in place of a
revision to run the template curve.`,
		Args: cobra.ExactArgs(2), //nolint:mnd // A server and a revision.
		RunE: func(_ *cobra.Command, args []string) error {
			revision, err := flags.Revision(args[1])
			if err != nil {
				return fmt.Errorf("curve: %w", err)
			}

			cfg, err := deps.config()
			if err != nil {
				return err
			}

			err = deps.curves.Rollback(deps.ctx, cfg, args[0], revision)
			if err != nil {
				return fmt.Errorf("curve of %s: %w", args[0], err)
			}

			return curve.WriteRolledBack(deps.stdout, args[0], revision)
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
		Use:   "show SERVER",
		Short: "Show the curve a server runs",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := deps.config()
			if err != nil {
				return err
			}

			view, err := deps.curves.Show(deps.ctx, cfg, args[0])
			if err != nil {
				return fmt.Errorf("curve of %s: %w", args[0], err)
			}

			return curve.WriteCurve(deps.stdout, args[0], &view)
		},
	}
}

// unlearn returns the unlearn subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func unlearn(deps *commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "unlearn SERVER",
		Short: "Stop gpsu from proposing revisions of a server's curve",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := deps.config()
			if err != nil {
				return err
			}

			err = deps.curves.Unlearn(deps.ctx, cfg, args[0])
			if err != nil {
				return fmt.Errorf("curve of %s: %w", args[0], err)
			}

			return curve.WriteUnlearned(deps.stdout, args[0])
		},
	}
}

// unpin returns the unpin subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func unpin(deps *commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "unpin SERVER",
		Short: "Let learning propose revisions for a server again",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := deps.config()
			if err != nil {
				return err
			}

			err = deps.curves.Unpin(deps.ctx, cfg, args[0])
			if err != nil {
				return fmt.Errorf("curve of %s: %w", args[0], err)
			}

			return curve.WriteUnpinned(deps.stdout, args[0])
		},
	}
}
