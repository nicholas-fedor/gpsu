// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package authz carries a request's signed-in user and guards routes by
// what they may do.
//
// The web server sets the caller once it has authenticated a request, and
// the API and the pages read it back and refuse what the caller's role,
// capabilities, or credential do not allow. Every refusal is a 403 with a
// short reason.
package authz
