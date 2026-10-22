// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package status serves the Status page.
//
// Only admins reach it. The page draws the status service's report. It says
// how each BMC answers and whether the database and the readiness check are
// healthy. It also shows the retention settings and the configuration file.
package status
