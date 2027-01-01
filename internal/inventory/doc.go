// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package inventory keeps the servers gpsu controls. They live in its
// database. Admins add, change, and remove them while gpsu runs.
//
// A server's password is sealed in the database or named in Vault. It never
// sits in the clear. A change reaches the store and the fleet together. A
// server the fleet refuses is never kept. A removed server hands its fans
// back to the iDRAC before it leaves. Its readings stay until they age out.
// Its curve revisions stay in the database. The audit log names each changed
// setting but never a password.
package inventory
