// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package server manages the servers a running gpsu controls. The server
// command uses it.
//
// It lists the servers and shows every setting of one. It adds a server and
// changes or removes one. It also tests a server's BMC. A password is
// typed at a terminal or piped in. It never comes from a flag.
package server
