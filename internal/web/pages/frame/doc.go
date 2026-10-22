// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package frame builds what every signed-in page shares.
//
// A page handler asks it for the caller and their preferences. It also gets
// the shell that layout draws around the page. The package says who controls
// each server's fans in the words the pages use. Its Router registers a
// page's routes behind the handlers that sign a browser in.
package frame
