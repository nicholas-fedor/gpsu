// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package browser tells what a browser expects from a request and what it
// shows when the request fails.
//
// It says whether htmx made a request and whether the browser shows the
// answer as a page. It finds the page a request came from, kept to a path on
// this site. An [Error] carries a refused request's words twice. A script
// reads a short message. A browser reads a page with a way on. Any other
// error gets a page chosen by its status code.
package browser
