// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package assets embeds the web UI's stylesheet, scripts, and images. It
// serves each under a name that carries a hash of its contents. Browsers may
// then cache it for good. A new release is never served from an old cache.
// A file that gzip makes smaller is compressed once. Browsers that accept gzip
// get it that way.
package assets
