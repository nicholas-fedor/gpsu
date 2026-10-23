// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package login signs the command line in to a gpsu server and out again.
// The login and logout commands use it.
//
// The gpsu server names the identity provider and the public client to sign
// in through. The sign-in uses the provider's device authorization grant
// (RFC 8628). The user approves it in a browser on any device. The tokens it
// leaves are checked against the gpsu server. They are then kept for the
// other commands.
package login
