// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package ui holds the parts that several of gpsu's web pages share.
//
// It holds the tones a state reads in. It draws who controls a server's fans
// and the tiles of its latest readings. Each page lives in its own
// subpackage. Package chart draws the SVG charts.
//
// Pages are templ components rendered on the server. htmx is the only
// JavaScript. It swaps in fragments the server renders and follows the live
// event stream. Every page also works as plain HTML forms and links.
//
// Tailwind builds the stylesheet from the components. Package assets embeds
// and serves it with the scripts and images.
package ui
