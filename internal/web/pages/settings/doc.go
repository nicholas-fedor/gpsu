// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package settings serves the admin's Settings pages.
//
// Only admins reach them. Access sets what each role may do and the limits on
// non-admins. Defaults picks the choices forms offer and start with. Backups
// lists the backups and makes one now. It restores a listed or uploaded backup
// after a review of what would change. Every change goes through a domain
// service. The service checks and audits it.
package settings
