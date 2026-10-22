// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package curve reads and changes a server's curve on a running gpsu, for the
// curve command.
//
// It shows the curve a server runs and its history. It exports a curve as
// YAML in the configuration file's form, and imports one as a new revision.
// It also rolls back to an earlier revision. It pins the curve and turns
// learning on or off.
package curve
