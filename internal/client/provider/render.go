// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package provider

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// Layout of the provider's table.
const (
	// minWidth is a cell's least width.
	minWidth = 0

	// tabWidth is the width of a tab.
	tabWidth = 8

	// padding separates the columns.
	padding = 2
)

// none stands in for an empty value.
const none = "none"

// WriteProvider writes the provider. Without one, it says how to set one.
//
// Parameters:
//   - out: where it goes.
//   - shown: the provider.
//
// Returns:
//   - error: a failed write.
func WriteProvider(out io.Writer, shown *rest.ProviderSettings) error {
	if !shown.Enabled {
		return writeText(out, "No identity provider is set. Set one with gpsu provider set.\n"+
			"Its web client must allow this redirect URL: "+shown.RedirectURL+"\n")
	}

	var text strings.Builder

	name := shown.Name
	if name == "" {
		name = "(generic)"
	}

	text.WriteString("Name\t" + name + "\n")
	text.WriteString("Issuer\t" + shown.Issuer + "\n")
	text.WriteString("Client ID\t" + shown.ClientID + "\n")
	text.WriteString("Client secret\t" + secretOf(shown) + "\n")
	text.WriteString("Redirect URL\t" + shown.RedirectURL + "\n")
	text.WriteString("Admins\t" + groupsOf(shown.Roles.Admins) + "\n")
	text.WriteString("Operators\t" + groupsOf(shown.Roles.Operators) + "\n")
	text.WriteString("Viewers\t" + groupsOf(shown.Roles.Viewers) + "\n")

	if len(shown.CLI) > 0 {
		text.WriteString("\nCLI ISSUER\tCLIENT ID\n")

		for _, client := range shown.CLI {
			text.WriteString(client.Issuer + "\t" + client.ClientID + "\n")
		}
	}

	return writeTable(out, text.String())
}

// WriteRemoved says the provider was removed.
//
// Parameters:
//   - out: where it goes.
//
// Returns:
//   - error: a failed write.
func WriteRemoved(out io.Writer) error {
	return writeText(out, "Identity provider removed. Its users are signed out.\n")
}

// WriteSaved says the provider was saved. It then writes it.
//
// Parameters:
//   - out: where it goes.
//   - saved: the provider.
//
// Returns:
//   - error: a failed write.
func WriteSaved(out io.Writer, saved *rest.ProviderSettings) error {
	err := writeText(out, "Identity provider saved. Sign-in uses it now.\n\n")
	if err != nil {
		return err
	}

	return WriteProvider(out, saved)
}

// groupsOf lists a role's groups.
//
// Parameters:
//   - groups: the groups.
//
// Returns:
//   - string: the groups, or "none".
func groupsOf(groups []string) string {
	if len(groups) == 0 {
		return none
	}

	return strings.Join(groups, ", ")
}

// secretOf says where the client secret is kept.
//
// Parameters:
//   - shown: the provider.
//
// Returns:
//   - string: where the secret is.
func secretOf(shown *rest.ProviderSettings) string {
	if shown.ClientSecretVault == nil {
		return "encrypted with the seal key"
	}

	return "in Vault at " + shown.ClientSecretVault.String()
}

// writeTable writes text whose cells are separated by tabs. It lines the
// cells up.
//
// Parameters:
//   - out: where it goes.
//   - text: the text.
//
// Returns:
//   - error: a failed write.
func writeTable(out io.Writer, text string) error {
	table := tabwriter.NewWriter(out, minWidth, tabWidth, padding, ' ', 0)

	_, err := io.WriteString(table, text)
	if err == nil {
		err = table.Flush()
	}

	if err != nil {
		return fmt.Errorf("write: %w", err)
	}

	return nil
}

// writeText writes text as it is.
//
// Parameters:
//   - out: where it goes.
//   - text: the text.
//
// Returns:
//   - error: a failed write.
func writeText(out io.Writer, text string) error {
	_, err := io.WriteString(out, text)
	if err != nil {
		return fmt.Errorf("write: %w", err)
	}

	return nil
}
