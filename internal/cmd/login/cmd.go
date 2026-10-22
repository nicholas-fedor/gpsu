// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package login

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/login"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/settings/flags"
)

// NewCommand returns the login command.
//
// Parameters:
//   - ctx: cancellation, such as the user giving up.
//   - stdout: stream the result is written to.
//   - stderr: stream the prompt is written to.
//   - loginer: signs in.
//   - lookupEnv: reads the server variable.
//   - store: keeps the sign-in, and names the last server signed in to.
//
// Returns:
//   - *cobra.Command: the login command.
func NewCommand(
	ctx context.Context, stdout, stderr io.Writer, loginer login.Loginer, lookupEnv config.LookupEnv,
	store *credentials.Store,
) *cobra.Command {
	clientFlags := &flags.Client{}

	command := &cobra.Command{
		Use:   "login",
		Short: "Sign the command line in to a gpsu server",
		Long: `Sign in to a running gpsu with its identity provider. gpsu prints a link
and a code. Open the link on any device, sign in there, and approve.

The sign-in is kept in the XDG state directory, readable only by you. The
other commands then use it. Its refresh token keeps it working until the
identity provider ends it.`,
		Example: `# Sign in to gpsu.example.
gpsu login --server https://gpsu.example

# Sign in again to the server you last signed in to.
gpsu login`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			server, err := clientFlags.ResolveServer(lookupEnv, store)
			if err != nil {
				return fmt.Errorf("login: %w", err)
			}

			session, err := loginer.Login(ctx, server, stderr)
			if err != nil {
				return fmt.Errorf("login to %s: %w", server, err)
			}

			return login.WriteSignedIn(stdout, session)
		},
	}
	clientFlags.Bind(command.Flags())

	return command
}
