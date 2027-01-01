// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package provider

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/provider"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/settings/flags"
)

// commandDeps are what the subcommands use.
type commandDeps struct {
	// ctx cancels the requests.
	ctx context.Context //nolint:containedctx // Cobra's run functions take no context of their own.

	// stdout receives the output.
	stdout io.Writer

	// providers manages the provider.
	providers provider.Providers

	// lookupEnv reads the environment.
	lookupEnv config.LookupEnv

	// store keeps the command line's sign-in.
	store *credentials.Store

	// clientFlags say where gpsu is and how to sign in.
	clientFlags *flags.Client
}

// errNotConfirmed reports a removal without --yes.
var errNotConfirmed = errors.New("removing the provider signs out every user of it. Add --yes to go ahead")

// NewCommand returns the provider command.
//
// Parameters:
//   - ctx: cancellation for the requests.
//   - stdout: where the output goes.
//   - providers: manages the provider.
//   - lookupEnv: reads the environment.
//   - store: keeps the command line's sign-in.
//
// Returns:
//   - *cobra.Command: the command.
func NewCommand(
	ctx context.Context, stdout io.Writer, providers provider.Providers, lookupEnv config.LookupEnv,
	store *credentials.Store,
) *cobra.Command {
	deps := &commandDeps{
		ctx: ctx, stdout: stdout, providers: providers, lookupEnv: lookupEnv, store: store,
		clientFlags: &flags.Client{},
	}

	command := &cobra.Command{
		Use:   "provider",
		Short: "Manage the identity provider users sign in through",
		Long: `Manage the OpenID Connect provider a running gpsu signs users in through.
gpsu keeps it in its database. Each change reaches sign-in at once.

Only admins manage it. Local accounts sign in whether a provider is set or not.

A client secret is typed at a terminal or piped in. It never comes from a flag.

gpsu encrypts the secret with the seal key. The provider can name a key in
Vault instead.

The groups mapped to each role give a user's role at their next sign-in. A
role set for a user in gpsu wins over their groups.`,
		Example: `# Set the provider. Type the web client's secret when asked.
gpsu provider set --name Authentik --issuer https://auth.example/application/o/gpsu/ \
  --client-id gpsu-web --admins gpsu-admins --viewers gpsu-viewers

# Let the command line sign in through its own public client.
gpsu provider set --cli-client 'https://auth.example/application/o/gpsu-cli/#gpsu-cli'

# Show the provider and the redirect URL its web client must allow.
gpsu provider show`,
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

	command.AddCommand(show(deps), set(deps), remove(deps))

	return command
}

// config resolves where gpsu is and how to sign in.
//
// Returns:
//   - client.Config: the configuration.
//   - error: a setting that does not resolve.
func (d *commandDeps) config() (client.Config, error) {
	cfg, err := d.clientFlags.Resolve(d.lookupEnv, d.store)
	if err != nil {
		return client.Config{}, fmt.Errorf("provider: %w", err)
	}

	return cfg, nil
}

// remove returns the remove subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func remove(deps *commandDeps) *cobra.Command {
	var yes bool

	command := &cobra.Command{
		Use:   "remove",
		Short: "Remove the identity provider and sign out its users",
		Long: `Remove the identity provider. Every user of the provider is signed out. Their
logins and tokens end.

Only local accounts sign in afterwards. The users stay listed with their roles.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if !yes {
				return fmt.Errorf("provider remove: %w", errNotConfirmed)
			}

			cfg, err := deps.config()
			if err != nil {
				return err
			}

			err = deps.providers.Remove(deps.ctx, cfg)
			if err != nil {
				return fmt.Errorf("provider remove: %w", err)
			}

			return provider.WriteRemoved(deps.stdout)
		},
	}
	command.Flags().BoolVar(&yes, flags.FlagYes, false, "remove it and sign out every user of the provider")

	return command
}

// set returns the set subcommand.
//
// Parameters:
//   - deps: what it uses.
//
// Returns:
//   - *cobra.Command: the subcommand.
func set(deps *commandDeps) *cobra.Command {
	providerFlags := &flags.Provider{}

	command := &cobra.Command{
		Use:   "set",
		Short: "Set the identity provider or change it",
		Long: `Set the identity provider or change it. The flags change only what they
name. gpsu checks that each issuer answers before it saves anything.

A first provider asks for the web client's secret unless
--client-secret-vault names it. A later change keeps the secret unless
--client-secret asks for a new one.

A new issuer signs out every user of the provider. Their subjects come from
the old provider. Add --yes to go ahead.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			edits, err := providerFlags.Resolve()
			if err != nil {
				return fmt.Errorf("provider set: %w", err)
			}

			cfg, err := deps.config()
			if err != nil {
				return err
			}

			saved, err := deps.providers.Set(deps.ctx, cfg, &edits)
			if err != nil {
				return fmt.Errorf("provider set: %w", err)
			}

			return provider.WriteSaved(deps.stdout, &saved)
		},
	}
	providerFlags.Bind(command.Flags())

	return command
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
		Use:   "show",
		Short: "Show the identity provider",
		Long: `Show the identity provider and the groups mapped to each role. It also shows
the redirect URL the web client must allow. The client secret is never
shown.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, err := deps.config()
			if err != nil {
				return err
			}

			shown, err := deps.providers.Show(deps.ctx, cfg)
			if err != nil {
				return fmt.Errorf("provider show: %w", err)
			}

			return provider.WriteProvider(deps.stdout, &shown)
		},
	}
}
