// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package ui renders gpsu's web pages.
//
// Pages are templ components rendered on the server. htmx, served from the
// binary, is the only JavaScript: it swaps fragments the server renders and
// follows the live event stream, so every page also works as plain HTML
// forms and links. Charts are SVG drawn here, with no chart library.
//
// The stylesheet is built by Tailwind from the components, and every
// embedded file is served under a name that carries a hash of its contents,
// so browsers may cache it for good and a new release is never served from
// an old cache.
package ui
