// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestTree builds a small command tree with every case the extractor handles: persistent and
// local flags, a hidden flag, a command group, a leaf with arguments and examples, and a hidden
// and a deprecated command that the pages leave out.
//
// Returns:
//   - *cobra.Command: the root of the tree.
func newTestTree() *cobra.Command {
	run := func(*cobra.Command, []string) {}

	root := &cobra.Command{Use: "app", Short: "Tool", Long: "App is a tool.", Run: run}
	root.PersistentFlags().String("data", "", "where data lives")
	root.PersistentFlags().String("level", "info", "how much to log")

	group := &cobra.Command{Use: "group", Short: "A group"}

	leaf := &cobra.Command{
		Use:     "leaf NAME",
		Short:   "A leaf",
		Long:    "A leaf",
		Example: "  app group leaf one\n  app group leaf two    # a comment",
		Run:     run,
	}
	leaf.Flags().Int("count", 0, "how many | pipes")
	leaf.Flags().BoolP("force", "f", false, "do it anyway")
	leaf.Flags().String("secret", "", "not for users")
	_ = leaf.Flags().MarkHidden("secret")

	group.AddCommand(leaf)
	root.AddCommand(
		group,
		&cobra.Command{Use: "hidden", Short: "Hidden", Hidden: true, Run: run},
		&cobra.Command{Use: "old", Short: "Old", Deprecated: "use group leaf", Run: run},
	)

	return root
}

// flagNames returns the names of the flag rows. A test can then compare them
// in order.
//
// Parameters:
//   - flags: the rows.
//
// Returns:
//   - []string: the flag names.
func flagNames(flags []flagDoc) []string {
	names := make([]string, 0, len(flags))
	for _, flag := range flags {
		names = append(names, flag.Name)
	}

	return names
}

// TestExtract covers the pages of a tree: paths, names, directories and addresses, usage lines,
// local and inherited flags, and the commands that are left out.
func TestExtract(t *testing.T) {
	t.Parallel()

	root := extract(newTestTree())

	assert.Equal(t, "app", root.Path)
	assert.Equal(t, "app", root.Name)
	assert.Empty(t, root.Dir, "the root command's page is the index")
	assert.Equal(t, "/usage/cli-reference/", root.URL)
	assert.Equal(t, "App is a tool.", root.Long)
	assert.Equal(t, []string{"app [flags]", "app [command]"}, root.Usage)
	assert.Equal(t, []string{"data", "level"}, flagNames(root.Flags))
	assert.Empty(t, root.Inherited)
	require.Len(t, root.Subcommands, 1, "the hidden and deprecated commands are left out")

	group := root.Subcommands[0]
	assert.Equal(t, "app group", group.Path)
	assert.Equal(t, "group", group.Name)
	assert.Equal(t, "group", group.Dir)
	assert.Equal(t, "/usage/cli-reference/group/", group.URL)
	assert.Equal(t, []string{"app group [command]"}, group.Usage)
	require.Len(t, group.Subcommands, 1)

	leaf := group.Subcommands[0]
	assert.Equal(t, "app group leaf", leaf.Path)
	assert.Equal(t, "leaf", leaf.Name)
	assert.Equal(t, "group/leaf", leaf.Dir, "a subcommand's page nests below its parent's")
	assert.Equal(t, "/usage/cli-reference/group/leaf/", leaf.URL)
	assert.Equal(t, []string{"app group leaf NAME [flags]"}, leaf.Usage)
	assert.Empty(t, leaf.Long, "a long description that repeats the short one is dropped")
	assert.Equal(t, "app group leaf one\napp group leaf two    # a comment", leaf.Example)
	assert.Equal(t, []string{"count", "force"}, flagNames(leaf.Flags), "the hidden flag is left out")
	assert.Equal(t, []string{"data", "level"}, flagNames(leaf.Inherited))
}

// TestFlatten covers the order of the pages below the root: each command, then its subcommands.
func TestFlatten(t *testing.T) {
	t.Parallel()

	docs := flatten(extract(newTestTree()))

	paths := make([]string, 0, len(docs))
	for _, doc := range docs {
		paths = append(paths, doc.Path)
	}

	assert.Equal(t, []string{"app group", "app group leaf"}, paths)
}

// TestFlagDocs covers the rows of a flag set. It checks their shorthands and
// types. A default that is its type's zero value is left out as cobra's help
// leaves it out.
func TestFlagDocs(t *testing.T) {
	t.Parallel()

	leaf := newTestTree().Commands()[0].Commands()[0]

	got := flagDocs(leaf.InheritedFlags())
	assert.Equal(t, []flagDoc{
		{Name: "data", Shorthand: "", Type: "string", Default: "", Usage: "where data lives"},
		{Name: "level", Shorthand: "", Type: "string", Default: "info", Usage: "how much to log"},
	}, got)

	got = flagDocs(leaf.LocalFlags())
	assert.Equal(t, []flagDoc{
		{Name: "count", Shorthand: "", Type: "int", Default: "", Usage: "how many | pipes"},
		{Name: "force", Shorthand: "f", Type: "bool", Default: "", Usage: "do it anyway"},
	}, got)
}

// TestLongText covers which long descriptions a page shows.
func TestLongText(t *testing.T) {
	t.Parallel()

	// tests lists a command's descriptions and the long text its page shows.
	tests := []struct {
		name  string
		short string
		long  string
		want  string
	}{
		{name: "missing", short: "Short", long: "", want: ""},
		{name: "repeats the short one", short: "Short", long: "  Short\n", want: ""},
		{name: "says more", short: "Short", long: "Short.\n\nMore detail.\n", want: "Short.\n\nMore detail."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, longText(&cobra.Command{Use: "x", Short: tt.short, Long: tt.long}))
		})
	}
}

// TestDedent covers removing the shared indentation of examples, including blank lines and
// lines indented deeper than the rest.
func TestDedent(t *testing.T) {
	t.Parallel()

	// tests lists example texts and the text a page shows.
	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "empty", text: "", want: ""},
		{name: "no indentation", text: "a\nb", want: "a\nb"},
		{name: "shared indentation", text: "  a\n  b", want: "a\nb"},
		{name: "deeper line", text: "  a\n    b", want: "a\n  b"},
		{name: "blank lines around and between", text: "\n  a\n\n  b  \n\n", want: "a\n\nb"},
		{name: "tabs", text: "\ta\n\tb", want: "a\nb"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, dedent(tt.text))
		})
	}
}
