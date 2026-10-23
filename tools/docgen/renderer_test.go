// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// renderPage renders a page with render into a temporary file and returns its text.
//
// Parameters:
//   - t: the test.
//   - render: renders the page to the path it is given.
//
// Returns:
//   - string: the page.
func renderPage(t *testing.T, render func(path string) error) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "page.md")
	require.NoError(t, render(path))

	page, err := os.ReadFile(path)
	require.NoError(t, err)

	return string(page)
}

// TestRenderCommand covers a command page: its frontmatter, description, usage, examples, and
// flag tables with an escaped pipe and an empty default.
func TestRenderCommand(t *testing.T) {
	t.Parallel()

	pages, err := newRenderer()
	require.NoError(t, err)

	leaf := extract(newTestTree()).Subcommands[0].Subcommands[0]
	page := renderPage(t, func(path string) error { return pages.renderCommand(leaf, path) })

	assert.True(t, strings.HasPrefix(page,
		"---\ntitle: \"app group leaf\"\nlinkTitle: \"leaf\"\ndescription: \"A leaf\"\ntype: docs\n---\n\nA leaf\n"),
		"the page starts with its frontmatter")

	for _, want := range []string{
		"## Usage\n\n```text\napp group leaf NAME [flags]\n```\n",
		"## Examples\n\n```bash\napp group leaf one\napp group leaf two    # a comment\n```\n",
		"| `--count` | int | | how many \\| pipes |\n",
		"| `-f`, `--force` | bool | | do it anyway |\n",
		"## Global flags\n",
		"| `--level` | string | `info` | how much to log |\n",
	} {
		assert.Contains(t, page, want)
	}

	assert.NotContains(t, page, "## Commands")
	assert.NotContains(t, page, "secret")
}

// TestRenderCommandGroup covers a command group's page. It lists its
// subcommands by their addresses on the site.
func TestRenderCommandGroup(t *testing.T) {
	t.Parallel()

	pages, err := newRenderer()
	require.NoError(t, err)

	group := extract(newTestTree()).Subcommands[0]
	page := renderPage(t, func(path string) error { return pages.renderCommand(group, path) })

	assert.Contains(t, page, "| [app group leaf](/usage/cli-reference/group/leaf/) | A leaf |\n")
	assert.NotContains(t, page, "## Examples")
	assert.NotContains(t, page, "\n## Flags")
}

// TestRenderIndex covers the index page: its frontmatter, the root's description and usage,
// every command by its address on the site, and the global flags.
func TestRenderIndex(t *testing.T) {
	t.Parallel()

	pages, err := newRenderer()
	require.NoError(t, err)

	root := extract(newTestTree())
	index := &indexDoc{Root: root, Commands: flatten(root)}
	page := renderPage(t, func(path string) error { return pages.renderIndex(index, path) })

	assert.True(t, strings.HasPrefix(page, "---\ntitle: \"CLI Reference\"\n"), "the page starts with its frontmatter")

	for _, want := range []string{
		"---\n\nApp is a tool.\n",
		"`app COMMAND --help`",
		"```text\napp [flags]\napp [command]\n```\n",
		"| [app group](/usage/cli-reference/group/) | A group |\n| [app group leaf](/usage/cli-reference/group/leaf/) | A leaf |\n",
		"| `--data` | string | | where data lives |\n",
	} {
		assert.Contains(t, page, want)
	}
}

// TestRenderIndexWithoutLong covers an index whose root has no long
// description. It shows the short one instead.
func TestRenderIndexWithoutLong(t *testing.T) {
	t.Parallel()

	pages, err := newRenderer()
	require.NoError(t, err)

	tree := newTestTree()
	tree.Long = ""

	page := renderPage(t, func(path string) error {
		return pages.renderIndex(&indexDoc{Root: extract(tree), Commands: nil}, path)
	})

	assert.Contains(t, page, "---\n\nTool\n")
	assert.NotContains(t, page, "## Commands")
}

// TestWriteFailures covers the two ways writing a page fails: data the template cannot read,
// and a path that cannot be written.
func TestWriteFailures(t *testing.T) {
	t.Parallel()

	pages, err := newRenderer()
	require.NoError(t, err)

	dir := t.TempDir()

	err = write(pages.command, 42, filepath.Join(dir, "page.md"))
	require.ErrorContains(t, err, "render")
	assert.NoFileExists(t, filepath.Join(dir, "page.md"))

	err = pages.renderCommand(extract(newTestTree()), filepath.Join(dir, "missing", "page.md"))
	require.ErrorContains(t, err, "write")
}

// TestFlagRef covers the flag cell, with and without a shorthand.
func TestFlagRef(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "`--json`", flagRef(flagDoc{Name: "json"}))
	assert.Equal(t, "`-f`, `--follow`", flagRef(flagDoc{Name: "follow", Shorthand: "f"}))
}

// TestQuote covers frontmatter values that would change the frontmatter unquoted: a colon, a
// quote, a hash and a line break all stay inside one double-quoted scalar.
func TestQuote(t *testing.T) {
	t.Parallel()

	assert.Equal(t, `"Plain"`, quote("Plain"))
	assert.Equal(t, `"key: value # not a comment"`, quote("key: value # not a comment"))
	assert.Equal(t, `"say \"hi\"\nthen go"`, quote("say \"hi\"\nthen go"))
	assert.Equal(t, `"Löwe – 1–6"`, quote("Löwe – 1–6"), "printable text stays as it is")
}

// TestCellEscaper covers the characters that would break a table row.
func TestCellEscaper(t *testing.T) {
	t.Parallel()

	assert.Equal(t, `a \| b c d`, cellEscaper.Replace("a | b\nc\r\nd"))
}
