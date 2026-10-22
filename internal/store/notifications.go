// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"fmt"
	"time"
)

// NotificationTarget is a notification target set in the web UI. Its URL
// holds the target's credentials, so the store keeps it sealed.
type NotificationTarget struct {
	// Updated is when it last changed.
	Updated time.Time

	// ID identifies it for its whole life. The sealed URL is bound to it.
	ID string

	// Name names it.
	Name string

	// Display is the URL without its credentials, such as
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

// NotificationTargets returns every target set in the web UI, by name.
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

// SaveNotificationTarget adds a target, or replaces the one with its ID.
//
// Parameters:
//   - ctx: cancellation.
//   - target: the target.
//
// Returns:
//   - error: a failed statement, such as for a name another target has.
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
