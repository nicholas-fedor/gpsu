// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"path"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Where the pages go on the site.
const (
	// indexFile is the page of every directory. The root command's page is the
	// reference's index. Each other command's page has a directory of its own.
	// A command's subcommands then nest below it.
	indexFile = "_index.md"

	// sectionURL is the address of the reference on the site. Every page's
	// address starts with it.
	sectionURL = "/usage/cli-reference/"
)

// zeroDefaults lists the default values cobra's help leaves out. Each is the
// zero value of its flag's type.
var zeroDefaults = []string{"", "false", "0", "0s", "[]"}

// extract builds the pages of a command and of its available subcommands. The
// binary's help leaves out hidden and deprecated commands. It also leaves out
// cobra's help command. So does extract.
//
// Parameters:
//   - cmd: the command to document.
//
// Returns:
//   - *commandDoc: the command's page with its subcommands' pages.
func extract(cmd *cobra.Command) *commandDoc {
	// Reading the inherited flags first merges them into the command's flag
	// set as running the command does. The usage line then matches the
	// binary's help.
	inherited := flagDocs(cmd.InheritedFlags())

	dir := pageDir(cmd)

	doc := &commandDoc{
		Path:        cmd.CommandPath(),
		Name:        cmd.Name(),
		Short:       cmd.Short,
		Long:        longText(cmd),
		Example:     dedent(cmd.Example),
		Dir:         dir,
		URL:         pageURL(dir),
		Usage:       usageLines(cmd),
		Flags:       flagDocs(cmd.LocalFlags()),
		Inherited:   inherited,
		Subcommands: nil,
	}

	for _, child := range cmd.Commands() {
		if !child.IsAvailableCommand() || child.IsAdditionalHelpTopicCommand() {
			continue
		}

		doc.Subcommands = append(doc.Subcommands, extract(child))
	}

	return doc
}

// flatten lists the pages below a page depth first in help order. The page
// itself is left out.
//
// Parameters:
//   - doc: the page to start from.
//
// Returns:
//   - []*commandDoc: the pages of every command below it.
func flatten(doc *commandDoc) []*commandDoc {
	pages := make([]*commandDoc, 0, len(doc.Subcommands))

	for _, sub := range doc.Subcommands {
		pages = append(pages, sub)
		pages = append(pages, flatten(sub)...)
	}

	return pages
}

// pageDir names a command's directory below the reference after its path
// without the root command. "gpsu curve show" gets "curve/show". The root
// command's page is the index.
//
// Parameters:
//   - cmd: the command.
//
// Returns:
//   - string: the directory with slashes, or "" for the root command.
func pageDir(cmd *cobra.Command) string {
	names := strings.Fields(cmd.CommandPath())

	return path.Join(names[1:]...)
}

// pageURL returns the site address of the page in a directory below the
// reference.
//
// Parameters:
//   - dir: the page's directory, or "" for the index.
//
// Returns:
//   - string: the address such as "/usage/cli-reference/curve/show/".
func pageURL(dir string) string {
	if dir == "" {
		return sectionURL
	}

	return sectionURL + dir + "/"
}

// longText returns the command's description beyond its one-line summary as
// Markdown.
//
// Parameters:
//   - cmd: the command.
//
// Returns:
//   - string: the long description. It is "" when it is missing or only
//     repeats Short.
func longText(cmd *cobra.Command) string {
	long := strings.TrimSpace(cmd.Long)
	if long == strings.TrimSpace(cmd.Short) {
		return ""
	}

	return helpMarkdown(long)
}

// usageLines returns the usage lines the command's help prints. A command
// that runs prints its command line. A command with subcommands also prints
// the subcommand form.
//
// Parameters:
//   - cmd: the command.
//
// Returns:
//   - []string: the usage lines.
func usageLines(cmd *cobra.Command) []string {
	var lines []string

	if cmd.Runnable() {
		lines = append(lines, cmd.UseLine())
	}

	if cmd.HasAvailableSubCommands() {
		lines = append(lines, cmd.CommandPath()+" [command]")
	}

	return lines
}

// flagDocs returns a row for each visible flag of a flag set in name order.
//
// Parameters:
//   - flags: the flag set.
//
// Returns:
//   - []flagDoc: the rows, or nil when every flag is hidden.
func flagDocs(flags *pflag.FlagSet) []flagDoc {
	var docs []flagDoc

	flags.VisitAll(func(flag *pflag.Flag) {
		if flag.Hidden {
			return
		}

		value := flag.DefValue
		if slices.Contains(zeroDefaults, value) {
			value = ""
		}

		docs = append(docs, flagDoc{
			Name:      flag.Name,
			Shorthand: flag.Shorthand,
			Type:      flag.Value.Type(),
			Default:   value,
			Usage:     flag.Usage,
		})
	})

	return docs
}

// dedent removes the indentation every non-blank line of a text shares. It
// also removes the blank lines and trailing spaces around the text.
//
// Parameters:
//   - text: the text such as a cobra example.
//
// Returns:
//   - string: the text without its common indentation.
func dedent(text string) string {
	lines := strings.Split(strings.Trim(text, "\n"), "\n")
	indent := -1

	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}

		width := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent < 0 || width < indent {
			indent = width
		}
	}

	for i, line := range lines {
		lines[i] = line[min(max(indent, 0), len(line)):]
	}

	return strings.TrimRight(strings.Join(lines, "\n"), " \t\n")
}
