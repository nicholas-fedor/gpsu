// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"fmt"
	"time"
)

// Event is one entry in the audit log.
type Event struct {
	// Time is when it happened.
	Time time.Time

	// Actor is who did it: a user's identity, or "gpsu" for the daemon.
	Actor string

	// Action is what happened, such as "start".
	Action string

	// Server is the server it concerns, or "" for none.
	Server string

	// Detail adds context, such as the number of servers.
	Detail string
}

// Audit actors and actions of the daemon.
const (
	// ActorDaemon is gpsu itself.
	ActorDaemon = "gpsu"

	// ActionStart is the daemon starting.
	ActionStart = "start"

	// ActionStop is the daemon stopping, with every server handed back.
	ActionStop = "stop"
)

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

// Events returns the audit log's newest events, newest first.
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
		"SELECT time_ms, actor, action, server, detail FROM audit ORDER BY time_ms DESC, id DESC LIMIT $1",
	), limit)
	if err != nil {
		return nil, fmt.Errorf("store: query audit: %w", err)
	}

	defer rows.Close()

	var events []Event

	for rows.Next() {
		var (
			event  Event
			timeMS int64
		)

		err = rows.Scan(&timeMS, &event.Actor, &event.Action, &event.Server, &event.Detail)
		if err != nil {
			return nil, fmt.Errorf("store: read audit: %w", err)
		}

		event.Time = time.UnixMilli(timeMS)
		events = append(events, event)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read audit: %w", err)
	}

	return events, nil
}
