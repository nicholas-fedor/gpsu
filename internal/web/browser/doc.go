// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package browser tells what a browser expects from a request.
//
// It says whether htmx made a request and tells htmx where to go next. It
// finds the page a request came from, kept to a path on this site. It starts
// the pages that no cache keeps.
package browser
