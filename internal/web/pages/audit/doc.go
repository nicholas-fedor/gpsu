// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package audit serves the Audit log page.
//
// Only admins reach it. The page lists the audit log's events, newest first,
// a page at a time. Filters narrow them, and one event's details show beside
// the list. The filtered events also download as CSV or JSON.
package audit
