// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package store keeps gpsu's history in a SQLite database: every control
// tick's sample, five-minute summaries of them, and an audit log of events.
//
// [Open] creates or migrates the database. Each migration is an embedded,
// numbered SQL file applied in its own transaction, and PRAGMA user_version
// records how many have run. A database migrated by a newer gpsu is refused
// rather than changed.
//
// [Writer] takes samples from the controllers without ever blocking them. A
// sample that finds the queue full is dropped and counted, so a slow disk can
// delay history but never a fan command. One goroutine writes the queue in
// batches, rolls finished five-minute buckets up into summaries, and deletes
// what is past its retention.
//
// The database uses a write-ahead log, which needs local block storage. It
// does not work on network file systems.
package store
