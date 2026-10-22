// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package overrides lets people take a server's fans for a while: a fixed
// speed, or a hand-off to the iDRAC.
//
// A fixed speed needs an operator, and a hand-off needs a role that may hand
// off, which every operator may. Every override ends within a day, so a
// forgotten one never outlives its purpose, and a fixed speed still stays
// within the server's hard limits. Every change is recorded in the audit
// log with who made it.
package overrides
