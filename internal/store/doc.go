// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package store keeps gpsu's history in a database. It holds every control
// tick's sample, five-minute summaries of them, and an audit log of events.
// It also keeps what people set up in gpsu. That is the users with their
// dashboards, the settings, and each server's curve revisions.
//
// SQLite is the default and keeps a local file. PostgreSQL serves deployments
// that keep their state off the pod. Queries are written once with $1-style
// placeholders. Each database's dialect rewrites them. They use only syntax
// both databases accept. ON CONFLICT DO NOTHING and FILTER are two examples.
// Only the table definitions differ. Each database has its own migrations.
//
// [Open] creates or migrates the database in one transaction. On PostgreSQL
// that transaction holds an advisory lock. Two processes then never migrate
// at once. Each migration is an embedded, numbered SQL file. The
// schema_migrations table records which have run. A database migrated by a
// newer gpsu is refused rather than changed. [OpenWith] runs a hook first
// when an existing database has migrations to run. A hook can back it up.
//
// [Writer] takes samples from the controllers without ever blocking them. A
// sample that finds the queue full is dropped and counted. A slow or
// unreachable database can therefore delay history but never a fan command.
// One goroutine writes the queue in batches. It also rolls finished
// five-minute buckets up into summaries and deletes what is past its
// retention. It writes the queue between the statements of that work.
//
// SQLite's write-ahead log needs local block storage. It does not work on
// network file systems.
package store
