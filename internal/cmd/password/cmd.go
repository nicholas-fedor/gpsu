// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package password

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/password"
)

// NewCommand returns the password command and its hash subcommand.
//
// Parameters:
//   - stdout: stream the hash is written to.
//   - hasher: reads the password and hashes it.
//
// Returns:
//   - *cobra.Command: the password command.
func NewCommand(stdout io.Writer, hasher password.Hasher) *cobra.Command {
	command := &cobra.Command{
		Use:   "password",
		Short: "Work with the passwords of local accounts",
		Args:  cobra.NoArgs,
	}

	command.AddCommand(&cobra.Command{
		Use:   "hash",
		Short: "Hash a password for a local account",
		Long: `Hash a password for a local account in the configuration file. At a
terminal, it asks for the password twice without showing it. Otherwise it
reads the first line of standard input. It writes an Argon2id hash for the
account's passwordHashFile or passwordHashVault.

A password has at least 15 characters.`,
		Example: `  gpsu password hash > secrets/admin-password-hash`,
		Args:    cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			hash, err := hasher.Hash()
			if err != nil {
				return fmt.Errorf("password hash: %w", err)
			}

			return password.WriteHash(stdout, hash)
		},
	})

	return command
}
