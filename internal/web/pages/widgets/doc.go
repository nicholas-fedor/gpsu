// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package widgets turns a dashboard's widgets into what a page draws.
//
// A Builder reads each widget's series in the caller's units and time zone. It
// hides what the caller's role may not see. The Overview draws whole widgets
// with it. A server's page draws its history chart with it.
package widgets
