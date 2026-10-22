// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package rest serves gpsu's JSON API under /api/v1. It serves the servers
// with their history, readings, and live event stream. It also serves
// dashboards, overrides, users, logins, tokens, preferences, and access
// settings.
//
// The web server authenticates every request before it reaches a route. Each
// route then refuses what the caller's role, capabilities, or credential do
// not allow.
package rest
