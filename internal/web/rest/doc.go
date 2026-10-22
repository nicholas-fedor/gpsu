// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package rest serves gpsu's JSON API under /api/v1: the servers and their
// history, readings, dashboards, overrides, users, logins, tokens,
// preferences, access settings, and the live event stream.
//
// The web server authenticates every request before it reaches a route, and
// each route then refuses what the caller's role, capabilities, or
// credential do not allow.
package rest
