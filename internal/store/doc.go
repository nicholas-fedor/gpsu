// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package store keeps gpsu's history in a database: every control tick's
// sample, five-minute summaries of them, and an audit log of events.
//
// SQLite, a local file, is the default. PostgreSQL serves deployments that keep
// their state off the pod. Queries are written once, with $1-style
// placeholders that each database's dialect rewrites, and use only syntax both
// accept, such as ON CONFLICT DO NOTHING and FILTER. Only the table
// definitions differ, in each database's own migrations.
//
// [Open] creates or migrates the database in one transaction, which on
// PostgreSQL holds an advisory lock so two processes never migrate at once.
// Each migration is an embedded, numbered SQL file, and schema_migrations
// records which have run. A database migrated by a newer gpsu is refused
// rather than changed.
//
// [Writer] takes samples from the controllers without ever blocking them. A
// sample that finds the queue full is dropped and counted, so a slow or
// unreachable database can delay history but never a fan command. One
// goroutine writes the queue in batches, rolls finished five-minute buckets up
// into summaries, and deletes what is past its retention.
//
// SQLite's write-ahead log needs local block storage. It does not work on
// network file systems.
package store
