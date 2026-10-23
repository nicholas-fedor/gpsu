// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package audit serves the Audit log page.
//
// Only admins reach it. The page lists the audit log's events a page at a time.
// The newest come first. Filters narrow them. One event's details show beside
// the list. The filtered events also download as CSV or JSON.
package audit
