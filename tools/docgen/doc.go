// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command docgen writes gpsu's CLI reference as Hugo content. Each command
// gets one page with front matter. The pages go into the CLI reference
// section of the site under docs. They come from the same cobra command tree
// the binary runs. No command is executed.
//
//	go run ./tools/docgen -out ./docs/content/usage/cli-reference
package main
