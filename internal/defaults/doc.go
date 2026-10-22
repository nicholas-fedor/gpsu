// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package defaults keeps the choices that forms offer and start with.
//
// Admins change them on the Settings page. The override presets and the
// longest an override may last apply to the pages and the API alike. The
// configuration file caps the longest override, and admins may only lower
// it. The token lifetimes and the expiry warning shape the token forms and
// tables. Unchanged, every choice matches the built-in defaults.
package defaults
