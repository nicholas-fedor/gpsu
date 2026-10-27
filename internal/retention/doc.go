// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package retention keeps how long gpsu keeps its history.
//
// Admins set it on the Backups page and through the API. Every reading stays
// 14 days and the five-minute summaries stay 400 days unless an admin
// changes them. The database's writer deletes older history each hour.
// Charts read summaries past the readings' limit.
package retention
