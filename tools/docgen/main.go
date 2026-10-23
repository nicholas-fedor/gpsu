// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/cmd"
)

// Exit codes.
const (
	// exitFailure reports a failed generation.
	exitFailure = 1

	// exitUsage reports bad flags as the flag package does.
	exitUsage = 2
)

// defaultOut is the directory the pages go to without -out. It is the CLI
// reference section of the Hugo site under docs.
const defaultOut = "./docs/content/usage/cli-reference"

// main writes the CLI reference and exits with the status of the run.
func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

// run parses the flags and writes the CLI reference.
//
// Parameters:
//   - args: the arguments after the program name.
//   - stderr: where flag errors and a failed generation are reported.
//
// Returns:
//   - int: 0 on success, 1 when generation fails, or 2 for bad flags.
func run(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("docgen", flag.ContinueOnError)
	flags.SetOutput(stderr)

	out := flags.String("out", defaultOut, "directory to write the Hugo pages to")

	err := flags.Parse(args)
	if err != nil {
		return exitUsage
	}

	err = generate(document(), *out)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "docgen:", err)

		return exitFailure
	}

	return 0
}

// document returns gpsu's command tree as the binary runs it. The tree has no
// dependencies. No command runs. cobra adds its completion command when the
// binary runs. So it is added here too.
//
// Returns:
//   - *cobra.Command: the root command.
func document() *cobra.Command {
	tree := cmd.DocRoot(context.Background())
	tree.InitDefaultCompletionCmd()

	return tree
}
