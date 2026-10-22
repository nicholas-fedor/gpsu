// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package layout draws the frame every signed-in page shares.
//
// The frame holds the sidebar with its servers and the sign-out form. A live
// bar says whether the page updates as samples arrive. Live updates replace
// the parts of the frame that a new sample changes. The package also draws
// the page shown after signing out.
package layout
