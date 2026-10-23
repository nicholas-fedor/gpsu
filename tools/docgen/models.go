// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

// commandDoc is one command's page. Its fields stay exported. text/template
// reads only exported fields.
type commandDoc struct {
	// Path is the full command path such as "gpsu curve show".
	Path string

	// Name is the command's own name such as "show". The site's navigation
	// shows it.
	Name string

	// Short is the one-line description.
	Short string

	// Long is the full description, or "" when the command has none beyond
	// Short.
	Long string

	// Example is the example block without its common indentation.
	Example string

	// Dir is the page's directory below the reference such as "curve/show".
	// It is "" for the root command. That command's page is the reference's
	// index.
	Dir string

	// URL is the page's address on the site such as
	// "/usage/cli-reference/curve/show/".
	URL string

	// Usage lists the usage lines the command's help prints.
	Usage []string

	// Flags lists the command's own flags.
	Flags []flagDoc

	// Inherited lists the flags the command inherits from its parents.
	Inherited []flagDoc

	// Subcommands lists the pages of the available subcommands in help order.
	Subcommands []*commandDoc
}

// flagDoc is one flag's row in a flag table.
type flagDoc struct {
	// Name is the long flag name without dashes.
	Name string

	// Shorthand is the one-letter shorthand, or "".
	Shorthand string

	// Type is the value type such as string or bool.
	Type string

	// Default is the default value. It is "" when that is the type's zero
	// value.
	Default string

	// Usage is the flag's description.
	Usage string
}

// indexDoc is the reference's index page. It is also the root command's page.
type indexDoc struct {
	// Root is the root command's page.
	Root *commandDoc

	// Commands lists every other command's page depth first in help order.
	Commands []*commandDoc
}
