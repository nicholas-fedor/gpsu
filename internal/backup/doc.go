// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package backup keeps what an admin set up safe across upgrades and
// mistakes.
//
// A backup holds the users and their preferences, the settings, the
// dashboards, and the API tokens. It never holds sessions, logins, readings,
// or the audit log. It never holds overrides either, so a restore cannot take
// fan control. Backups are gzipped JSON files in one directory, written whole
// and read back before they count. A restore first backs up the state it
// replaces, so it can be undone.
package backup
