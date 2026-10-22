// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package users serves the admin pages that manage users.
//
// Only admins reach them. The list finds users by name or email and narrows
// them by role or status. A user's page sets their role in gpsu and disables
// or enables them. It also ends their logins and revokes their tokens. Every
// change is audited by the users service.
package users
