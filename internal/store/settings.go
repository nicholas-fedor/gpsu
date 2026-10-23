// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Setting returns the JSON document stored under a setting's name.
//
// Parameters:
//   - ctx: cancellation.
//   - name: the setting's name.
//
// Returns:
//   - string: the document.
//   - error: [ErrNotFound] when an admin never changed it, or a failed query.
func (s *Store) Setting(ctx context.Context, name string) (string, error) {
	return s.document(ctx, "SELECT value FROM settings WHERE name = $1", name)
}

// PutSetting stores a setting's JSON document. It replaces any stored before.
//
// Parameters:
//   - ctx: cancellation.
//   - name: the setting's name.
//   - value: the document.
//   - at: when it changed.
//   - by: the subject of the admin who changed it.
//
// Returns:
//   - error: a failed statement.
func (s *Store) PutSetting(ctx context.Context, name, value string, at time.Time, by string) error {
	err := s.exec(ctx, s.db, `INSERT INTO settings (name, value, updated_ms, updated_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value, updated_ms = excluded.updated_ms,
			updated_by = excluded.updated_by`, name, value, at.UnixMilli(), by)
	if err != nil {
		return fmt.Errorf("store: put setting: %w", err)
	}

	return nil
}

// DeleteSetting deletes a setting. Its defaults then apply again.
//
// Parameters:
//   - ctx: cancellation.
//   - name: the setting's name.
//
// Returns:
//   - error: a failed statement.
func (s *Store) DeleteSetting(ctx context.Context, name string) error {
	err := s.exec(ctx, s.db, "DELETE FROM settings WHERE name = $1", name)
	if err != nil {
		return fmt.Errorf("store: delete setting: %w", err)
	}

	return nil
}

// Preferences returns a user's preferences as a JSON document.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//
// Returns:
//   - string: the document.
//   - error: [ErrNotFound] when the user never saved any, or a failed query.
func (s *Store) Preferences(ctx context.Context, subject string) (string, error) {
	return s.document(ctx, "SELECT value FROM preferences WHERE subject = $1", subject)
}

// PutPreferences stores a user's preferences. It replaces any stored before.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - value: the JSON document.
//   - at: when they changed.
//
// Returns:
//   - error: a failed statement such as one for a user never seen.
func (s *Store) PutPreferences(ctx context.Context, subject, value string, at time.Time) error {
	err := s.exec(ctx, s.db, `INSERT INTO preferences (subject, value, updated_ms) VALUES ($1, $2, $3)
		ON CONFLICT (subject) DO UPDATE SET value = excluded.value, updated_ms = excluded.updated_ms`,
		subject, value, at.UnixMilli())
	if err != nil {
		return fmt.Errorf("store: put preferences: %w", err)
	}

	return nil
}

// document reads the one value a query selects.
//
// Parameters:
//   - ctx: cancellation.
//   - query: a query that takes one argument.
//   - arg: the argument.
//
// Returns:
//   - string: the value.
//   - error: [ErrNotFound] for no row, or a failed query.
func (s *Store) document(ctx context.Context, query, arg string) (string, error) {
	var value string

	err := s.db.QueryRowContext(ctx, s.dialect.rebind(query), arg).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}

	if err != nil {
		return "", fmt.Errorf("store: read document: %w", err)
	}

	return value, nil
}
