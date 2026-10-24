// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Event is one entry in the audit log.
type Event struct {
	// Time is when it happened.
	Time time.Time

	// Actor is who did it: a user's identity, or "gpsu" for the daemon.
	Actor string

	// Action is what happened. An example is "start".
	Action string

	// Server is the server it concerns, or "" for none.
	Server string

	// Detail adds context such as the number of servers.
	Detail string

	// ID identifies it. Later events have larger IDs.
	ID int64
}

// EventQuery picks events from the audit log. Zero fields pick everything.
type EventQuery struct {
	// From is the earliest time, or the zero time for no limit.
	From time.Time

	// To is the latest time, or the zero time for no limit.
	To time.Time

	// Actor is who did it, or "" for anyone.
	Actor string

	// Action is what happened, or "" for anything.
	Action string

	// Server is the server it concerns, or "" for any.
	Server string

	// Search is text the detail holds in any case, or "" for any.
	Search string

	// Before picks only events older than this ID, or 0 for no limit.
	Before int64

	// After picks only events newer than this ID, or 0 for no limit.
	After int64

	// Limit is the most events to return.
	Limit int
}

// Audit actors and actions of the daemon.
const (
	// ActorDaemon is gpsu itself.
	ActorDaemon = "gpsu"

	// ActorCommandLine is someone at the command line of gpsu's host.
	ActorCommandLine = "command line"

	// ActionStart is the daemon starting.
	ActionStart = "start"

	// ActionStop is the daemon stopping after it handed every server back.
	ActionStop = "stop"
)

// likeEscaper escapes the characters LIKE treats as wildcards and its escape
// character. A search then matches them as written.
var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// Audit appends an event to the audit log.
//
// Parameters:
//   - ctx: cancellation.
//   - event: the event.
//
// Returns:
//   - error: a failed insert.
func (s *Store) Audit(ctx context.Context, event Event) error {
	err := s.exec(ctx, s.db,
		"INSERT INTO audit (time_ms, actor, action, server, detail) VALUES ($1, $2, $3, $4, $5)",
		event.Time.UnixMilli(), event.Actor, event.Action, event.Server, event.Detail)
	if err != nil {
		return fmt.Errorf("store: audit %s: %w", event.Action, err)
	}

	return nil
}

// Events returns the audit log's newest events sorted newest first.
//
// Parameters:
//   - ctx: cancellation.
//   - limit: the most events to return.
//
// Returns:
//   - []Event: the events.
//   - error: a failed query.
func (s *Store) Events(ctx context.Context, limit int) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, s.dialect.rebind(
		"SELECT id, time_ms, actor, action, server, detail FROM audit ORDER BY time_ms DESC, id DESC LIMIT $1",
	), limit)
	if err != nil {
		return nil, fmt.Errorf("store: query audit: %w", err)
	}

	return scanEvents(rows)
}

// CountEvents counts the events a query picks. It ignores the query's cursors
// and limit.
//
// Parameters:
//   - ctx: cancellation.
//   - query: the events to count.
//
// Returns:
//   - int: how many there are.
//   - error: a failed query.
func (s *Store) CountEvents(ctx context.Context, query EventQuery) (int, error) {
	query.Before, query.After = 0, 0

	where, args := query.where()

	var count int

	err := s.db.QueryRowContext(ctx, s.dialect.rebind("SELECT COUNT(*) FROM audit"+where), args...).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("store: count audit: %w", err)
	}

	return count, nil
}

// Event returns one event of the audit log.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the event.
//
// Returns:
//   - Event: the event.
//   - error: [ErrNotFound], or a failed query.
func (s *Store) Event(ctx context.Context, id int64) (Event, error) {
	rows, err := s.db.QueryContext(ctx, s.dialect.rebind(
		"SELECT id, time_ms, actor, action, server, detail FROM audit WHERE id = $1",
	), id)
	if err != nil {
		return Event{}, fmt.Errorf("store: query audit: %w", err)
	}

	events, err := scanEvents(rows)
	if err != nil {
		return Event{}, err
	}

	if len(events) == 0 {
		return Event{}, ErrNotFound
	}

	return events[0], nil
}

// EventValues returns the distinct actors and actions in the audit log. They
// are the values to choose among.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - actors: every actor in sorted order.
//   - actions: every action in sorted order.
//   - err: a failed query.
//
//nolint:nonamedreturns // Same-type returns need names.
func (s *Store) EventValues(ctx context.Context) (actors, actions []string, err error) {
	actors, err = s.distinct(ctx, "actor")
	if err != nil {
		return nil, nil, err
	}

	actions, err = s.distinct(ctx, "action")
	if err != nil {
		return nil, nil, err
	}

	return actors, actions, nil
}

// QueryEvents returns the events a query picks sorted newest first. With
// After, they are the oldest events newer than it. They still come newest
// first.
//
// Parameters:
//   - ctx: cancellation.
//   - query: the events to pick.
//
// Returns:
//   - []Event: the events.
//   - error: a failed query.
func (s *Store) QueryEvents(ctx context.Context, query EventQuery) ([]Event, error) {
	where, args := query.where()
	order := " ORDER BY id DESC"

	if query.After > 0 {
		order = " ORDER BY id ASC"
	}

	args = append(args, query.Limit)

	rows, err := s.db.QueryContext(ctx, s.dialect.rebind(
		"SELECT id, time_ms, actor, action, server, detail FROM audit"+where+order+
			" LIMIT $"+strconv.Itoa(len(args)),
	), args...)
	if err != nil {
		return nil, fmt.Errorf("store: query audit: %w", err)
	}

	events, err := scanEvents(rows)
	if err != nil {
		return nil, err
	}

	if query.After > 0 {
		slices.Reverse(events)
	}

	return events, nil
}

// distinct returns the distinct values of one of the audit log's columns.
//
// Parameters:
//   - ctx: cancellation.
//   - column: a column only this package names.
//
// Returns:
//   - []string: the values in sorted order.
//   - error: a failed query.
func (s *Store) distinct(ctx context.Context, column string) ([]string, error) {
	//nolint:gosec // The column is one this package names, never input.
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT "+column+" FROM audit ORDER BY "+column)
	if err != nil {
		return nil, fmt.Errorf("store: query audit %ss: %w", column, err)
	}

	defer rows.Close()

	var values []string

	for rows.Next() {
		var value string

		err = rows.Scan(&value)
		if err != nil {
			return nil, fmt.Errorf("store: read audit %ss: %w", column, err)
		}

		values = append(values, value)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read audit %ss: %w", column, err)
	}

	return values, nil
}

// where returns the WHERE clause that picks a query's events and its
// arguments. The arguments are numbered from $1.
//
// Returns:
//   - string: the clause, or "" when it picks everything.
//   - []any: the arguments.
func (q *EventQuery) where() (string, []any) {
	var (
		conditions []string
		args       []any
	)

	add := func(condition string, arg any) {
		args = append(args, arg)
		conditions = append(conditions, strings.ReplaceAll(condition, "?", "$"+strconv.Itoa(len(args))))
	}

	if !q.From.IsZero() {
		add("time_ms >= ?", q.From.UnixMilli())
	}

	if !q.To.IsZero() {
		add("time_ms <= ?", q.To.UnixMilli())
	}

	for _, match := range [][2]string{{"actor", q.Actor}, {"action", q.Action}, {"server", q.Server}} {
		if match[1] != "" {
			add(match[0]+" = ?", match[1])
		}
	}

	if q.Search != "" {
		add(`LOWER(detail) LIKE ? ESCAPE '\'`, "%"+likeEscaper.Replace(strings.ToLower(q.Search))+"%")
	}

	if q.Before > 0 {
		add("id < ?", q.Before)
	}

	if q.After > 0 {
		add("id > ?", q.After)
	}

	if len(conditions) == 0 {
		return "", nil
	}

	return " WHERE " + strings.Join(conditions, " AND "), args
}

// scanEvents reads events from rows and closes them.
//
// Parameters:
//   - rows: rows of id, time_ms, actor, action, server, and detail.
//
// Returns:
//   - []Event: the events.
//   - error: a failed read.
func scanEvents(rows *sql.Rows) ([]Event, error) {
	defer rows.Close()

	var events []Event

	for rows.Next() {
		var (
			event  Event
			timeMS int64
		)

		err := rows.Scan(&event.ID, &timeMS, &event.Actor, &event.Action, &event.Server, &event.Detail)
		if err != nil {
			return nil, fmt.Errorf("store: read audit: %w", err)
		}

		event.Time = time.UnixMilli(timeMS)
		events = append(events, event)
	}

	err := rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read audit: %w", err)
	}

	return events, nil
}
