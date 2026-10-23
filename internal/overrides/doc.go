// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package overrides lets people take a server's fans for a while. They may
// set a fixed speed or hand off to the iDRAC.
//
// A fixed speed needs an operator. A hand-off needs a role that may hand off.
// Every operator may hand off. Every override ends within a day. A forgotten
// one therefore never outlives its purpose. A fixed speed still stays within
// the server's hard limits. Every change is recorded in the audit log with
// who made it.
package overrides
