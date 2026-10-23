// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"
)

// dirMode is the mode of a created output directory.
const dirMode = 0o750

// generate writes the reference's index and one page per available command of
// a tree. Each command's page goes in a directory of its own below its
// parent's. generate then removes the pages of commands the tree no longer
// has.
//
// Parameters:
//   - root: the root of the command tree.
//   - out: the output directory. It is created when missing.
//
// Returns:
//   - error: a failure to create a directory, write a page, or remove a stale
//     one.
func generate(root *cobra.Command, out string) error {
	err := os.MkdirAll(out, dirMode)
	if err != nil {
		return fmt.Errorf("create %s: %w", out, err)
	}

	pages, err := newRenderer()
	if err != nil {
		return err
	}

	doc := extract(root)
	commands := flatten(doc)

	err = pages.renderIndex(&indexDoc{Root: doc, Commands: commands}, filepath.Join(out, indexFile))
	if err != nil {
		return err
	}

	written := make(map[string]bool, len(commands))

	for _, command := range commands {
		dir := filepath.Join(out, filepath.FromSlash(command.Dir))

		err = os.MkdirAll(dir, dirMode)
		if err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}

		err = pages.renderCommand(command, filepath.Join(dir, indexFile))
		if err != nil {
			return err
		}

		written[command.Dir] = true
	}

	return prune(out, written)
}

// prune removes the pages in a directory that the last run did not write. A
// removed or renamed command then leaves no page behind. prune also removes
// the directories that held only such a page. It removes only the page file
// of each directory. Every other file stays with its directory.
//
// Parameters:
//   - out: the output directory.
//   - written: the directories of the pages the run wrote. They use slashes
//     and are relative to out.
//
// Returns:
//   - error: a failure to list the directories or to remove a stale page or
//     directory.
func prune(out string, written map[string]bool) error {
	var stale []string

	err := filepath.WalkDir(out, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		rel, relErr := filepath.Rel(out, path)
		if relErr != nil {
			return fmt.Errorf("list pages: %w", relErr)
		}

		if entry.IsDir() && rel != "." && !written[filepath.ToSlash(rel)] {
			stale = append(stale, path)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("list pages: %w", err)
	}

	// The deepest directories go first. A stale parent is then empty by its
	// turn.
	slices.Reverse(stale)

	for _, dir := range stale {
		err = removeStale(dir)
		if err != nil {
			return err
		}
	}

	return nil
}

// removeStale removes the page of a directory the last run did not write. It
// removes the directory too once nothing else is left in it.
//
// Parameters:
//   - dir: the directory.
//
// Returns:
//   - error: a failure to remove the page, list the directory, or remove it.
func removeStale(dir string) error {
	err := os.Remove(filepath.Join(dir, indexFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove stale page: %w", err)
	}

	left, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("remove stale page: %w", err)
	}

	if len(left) > 0 {
		return nil
	}

	err = os.Remove(dir)
	if err != nil {
		return fmt.Errorf("remove stale page: %w", err)
	}

	return nil
}
