// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package backup keeps what an admin set up safe across upgrades and
// mistakes.
//
// A backup holds these:
//
//   - the servers
//   - each server's curve with its revisions
//   - the users with their preferences, local accounts, and second factors
//   - the API tokens
//   - the settings
//   - the dashboards
//   - the themes
//
// It never holds sessions, logins, readings, or the audit log. It never holds
// overrides either. A restore therefore cannot take fan control. Backups are
// gzipped JSON files in one directory. Each is written whole and read back
// before it counts. A restore first backs up the state it replaces. It can
// then be undone.
package backup
