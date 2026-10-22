// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package pages draws gpsu's web pages for signed-in browsers.
//
// Each page builds its views from the domain services and the live state. The
// views use the signed-in user's units, time zone, and clock. The page renders
// them with the components of package ui. What a role may not see is left out
// here, as the API leaves it out of its answers.
package pages
