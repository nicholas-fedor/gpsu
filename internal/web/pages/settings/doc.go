// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package settings serves the admin's Settings pages.
//
// Only admins reach them. Access sets what each role may do and the limits
// on non-admins. Every change goes through the domain service, which checks
// and audits it.
package settings
