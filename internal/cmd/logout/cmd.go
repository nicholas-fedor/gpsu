// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package logout

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/client/login"
)

// NewCommand returns the logout command.
//
// Parameters:
//   - stdout: stream the result is written to.
//   - loginer: forgets the sign-in.
//
// Returns:
//   - *cobra.Command: the logout command.
func NewCommand(stdout io.Writer, loginer login.Loginer) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Forget the command line's sign-in",
		Long: `Forget the sign-in gpsu login kept. The tokens stay valid at the identity
provider until they expire. End the session there to end them at once.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			server, err := loginer.Logout()
			if err != nil {
				return fmt.Errorf("logout: %w", err)
			}

			return login.WriteSignedOut(stdout, server)
		},
	}
}
