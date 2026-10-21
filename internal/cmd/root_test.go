// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package cmd

import (
	"bytes"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/version"
)

// TestNewRoot checks the tree is silenced and carries every subcommand.
//
// Silencing matters because the composition root prints errors itself. Cobra
// printing them too would show each error twice.
func TestNewRoot(t *testing.T) {
	t.Parallel()

	root := NewRoot(t.Context(), Dependencies{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Prober: nil, LookupEnv: nil, ReadFile: nil})

	assert.Equal(t, version.Name, root.Use, "the command tree and the version line name the program alike")
	assert.True(t, root.SilenceUsage)
	assert.True(t, root.SilenceErrors)

	found, _, err := root.Find([]string{"version"})
	require.NoError(t, err)
	assert.Equal(t, "version", found.Name())
}

// TestDocRoot checks the documentation tree carries the same commands as the
// shipped tree, so the generated reference cannot drift from the binary.
func TestDocRoot(t *testing.T) {
	t.Parallel()

	shipped := NewRoot(t.Context(), Dependencies{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Prober: nil, LookupEnv: nil, ReadFile: nil})
	documented := DocRoot(t.Context())

	names := func(root interface{ Commands() []*cobra.Command }) []string {
		out := make([]string, 0, len(root.Commands()))
		for _, command := range root.Commands() {
			out = append(out, command.Name())
		}

		return out
	}

	assert.Equal(t, names(shipped), names(documented))
}

// TestRunHelp checks help reaches the output stream.
func TestRunHelp(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	root := NewRoot(t.Context(), Dependencies{Stdout: &out, Stderr: &out, Prober: nil, LookupEnv: nil, ReadFile: nil})
	root.SetOut(&out)

	require.NoError(t, runHelp(root, nil))
	assert.Contains(t, out.String(), "Usage:")
}
