// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package access decides what each role may do beyond its fixed rights.
//
// A role's rank fixes some rights: an operator may override fans and an admin
// may manage users. Everything else is a capability. Examples are building
// dashboards and charting connection health. Its secure default lives in code
// and starts viewers and operators locked down. An admin may turn capabilities
// on or off for viewers and operators. Only those changes are stored. A
// capability added by a later gpsu starts at its default. Resetting to the
// defaults deletes the stored changes. Admins always have every capability.
package access
