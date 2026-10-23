// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"fmt"
	"math"
	"time"
)

// NotificationTarget is a notification target set in the web UI. Its URL
// holds the target's credentials. The store therefore keeps it sealed.
type NotificationTarget struct {
	// Updated is when it last changed.
	Updated time.Time

	// ID identifies it for its whole life. The sealed URL is bound to it.
	ID string

	// Name names it.
	Name string

	// Display is the URL without its credentials. An example is
	// "gotify://gotify.lan".
	Display string

	// KeyID names the key the URL is sealed under.
	KeyID string

	// UpdatedBy is who last changed it.
	UpdatedBy string

	// SealedURL is the sealed URL.
	SealedURL []byte

	// MinSeverity is the least urgent event it receives.
	MinSeverity int

	// Enabled lets it receive events.
	Enabled bool
}

// NotificationRecord is one notification gpsu sent and what became of it at
// each target.
type NotificationRecord struct {
	// Time is when it happened.
	Time time.Time

	// ID identifies it.
	ID string

	// Server is the server it concerns, or "" for gpsu itself.
	Server string

	// Title is its summary.
	Title string

	// Deliveries are each target's outcome as JSON. They never hold a URL.
	Deliveries string

	// Severity is how urgent it was.
	Severity int
}

// NotificationTargets returns every target set in the web UI sorted by name.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []NotificationTarget: the targets.
//   - error: a failed query.
func (s *Store) NotificationTargets(ctx context.Context) ([]NotificationTarget, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, enabled, min_severity, display, key_id, sealed_url,
		updated_ms, updated_by FROM notification_targets ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: query notification targets: %w", err)
	}

	defer rows.Close()

	var targets []NotificationTarget

	for rows.Next() {
		var (
			target    NotificationTarget
			updatedMS int64
		)

		err = rows.Scan(&target.ID, &target.Name, &target.Enabled, &target.MinSeverity, &target.Display,
			&target.KeyID, &target.SealedURL, &updatedMS, &target.UpdatedBy)
		if err != nil {
			return nil, fmt.Errorf("store: read notification target: %w", err)
		}

		target.Updated = time.UnixMilli(updatedMS)
		targets = append(targets, target)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read notification targets: %w", err)
	}

	return targets, nil
}

// SaveNotificationTarget adds a target or replaces the one with its ID.
//
// Parameters:
//   - ctx: cancellation.
//   - target: the target.
//
// Returns:
//   - error: a failed statement such as one for a name another target has.
func (s *Store) SaveNotificationTarget(ctx context.Context, target *NotificationTarget) error {
	err := s.exec(ctx, s.db, `INSERT INTO notification_targets
		(id, name, enabled, min_severity, display, key_id, sealed_url, updated_ms, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, enabled = excluded.enabled,
			min_severity = excluded.min_severity, display = excluded.display, key_id = excluded.key_id,
			sealed_url = excluded.sealed_url, updated_ms = excluded.updated_ms, updated_by = excluded.updated_by`,
		target.ID, target.Name, target.Enabled, target.MinSeverity, target.Display, target.KeyID, target.SealedURL,
		target.Updated.UnixMilli(), target.UpdatedBy)
	if err != nil {
		return fmt.Errorf("store: save notification target: %w", err)
	}

	return nil
}

// DeleteNotificationTarget removes a target.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the target.
//
// Returns:
//   - error: [ErrNotFound], or a failed statement.
func (s *Store) DeleteNotificationTarget(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind("DELETE FROM notification_targets WHERE id = $1"), id)
	if err != nil {
		return fmt.Errorf("store: delete notification target: %w", err)
	}

	return affected(result)
}

// SaveNotification records a notification. As its deliveries finish, it
// replaces the record with its ID.
//
// Parameters:
//   - ctx: cancellation.
//   - record: the notification.
//
// Returns:
//   - error: a failed statement.
func (s *Store) SaveNotification(ctx context.Context, record *NotificationRecord) error {
	err := s.exec(ctx, s.db, `INSERT INTO notification_history (id, time_ms, server, severity, title, deliveries)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (id) DO UPDATE SET deliveries = excluded.deliveries`,
		record.ID, record.Time.UnixMilli(), record.Server, record.Severity, record.Title, record.Deliveries)
	if err != nil {
		return fmt.Errorf("store: save notification: %w", err)
	}

	return nil
}

// NotificationHistory returns the notifications before a time sorted newest
// first.
//
// Parameters:
//   - ctx: cancellation.
//   - before: the time to page back from. The zero time means now.
//   - limit: the most notifications to return.
//
// Returns:
//   - []NotificationRecord: the notifications.
//   - error: a failed query.
func (s *Store) NotificationHistory(ctx context.Context, before time.Time, limit int) ([]NotificationRecord, error) {
	beforeMS := int64(math.MaxInt64)
	if !before.IsZero() {
		beforeMS = before.UnixMilli()
	}

	rows, err := s.db.QueryContext(ctx, s.dialect.rebind(`SELECT id, time_ms, server, severity, title, deliveries
		FROM notification_history WHERE time_ms < $1 ORDER BY time_ms DESC, id LIMIT $2`), beforeMS, limit)
	if err != nil {
		return nil, fmt.Errorf("store: query notification history: %w", err)
	}

	defer rows.Close()

	var records []NotificationRecord

	for rows.Next() {
		var (
			record NotificationRecord
			timeMS int64
		)

		err = rows.Scan(&record.ID, &timeMS, &record.Server, &record.Severity, &record.Title, &record.Deliveries)
		if err != nil {
			return nil, fmt.Errorf("store: read notification: %w", err)
		}

		record.Time = time.UnixMilli(timeMS)
		records = append(records, record)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read notification history: %w", err)
	}

	return records, nil
}
