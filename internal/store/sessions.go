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

// Sessions keeps web sessions in the store's sessions table. It has the
// method set of the web framework's storage interface. Sessions therefore
// survive a restart and live wherever the rest of the history lives.
type Sessions struct {
	// store is the database.
	store *Store

	// now returns the current time for expiry checks.
	now func() time.Time
}

// NewSessions returns the session storage of a store.
//
// Parameters:
//   - store: the database.
//
// Returns:
//   - *Sessions: the session storage.
func NewSessions(store *Store) *Sessions {
	return &Sessions{store: store, now: time.Now}
}

// Close does nothing. The store owns the database.
//
// Returns:
//   - error: always nil.
func (s *Sessions) Close() error {
	return nil
}

// Delete deletes a session.
//
// Parameters:
//   - key: the session ID.
//
// Returns:
//   - error: a failed statement.
func (s *Sessions) Delete(key string) error {
	ctx, cancel := context.WithTimeout(context.Background(), operationTimeout)
	defer cancel()

	return s.DeleteWithContext(ctx, key)
}

// DeleteWithContext deletes a session.
//
// Parameters:
//   - ctx: cancellation.
//   - key: the session ID.
//
// Returns:
//   - error: a failed statement.
func (s *Sessions) DeleteWithContext(ctx context.Context, key string) error {
	if key == "" {
		return nil
	}

	err := s.store.exec(ctx, s.store.db, "DELETE FROM sessions WHERE key = $1", key)
	if err != nil {
		return fmt.Errorf("store: delete session: %w", err)
	}

	return nil
}

// Get returns a session's data.
//
// Parameters:
//   - key: the session ID.
//
// Returns:
//   - []byte: the data, or nil for a session that does not exist or expired.
//   - error: a failed query.
func (s *Sessions) Get(key string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), operationTimeout)
	defer cancel()

	return s.GetWithContext(ctx, key)
}

// GetWithContext returns a session's data.
//
// Parameters:
//   - ctx: cancellation.
//   - key: the session ID.
//
// Returns:
//   - []byte: the data, or nil for a session that does not exist or expired.
//   - error: a failed query.
func (s *Sessions) GetWithContext(ctx context.Context, key string) ([]byte, error) {
	if key == "" {
		return nil, nil
	}

	var value []byte

	err := s.store.db.QueryRowContext(ctx, s.store.dialect.rebind(
		"SELECT value FROM sessions WHERE key = $1 AND (expires_ms = 0 OR expires_ms > $2)",
	),
		key, s.now().UnixMilli()).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("store: get session: %w", err)
	}

	return value, nil
}

// Reset deletes every session.
//
// Returns:
//   - error: a failed statement.
func (s *Sessions) Reset() error {
	ctx, cancel := context.WithTimeout(context.Background(), operationTimeout)
	defer cancel()

	return s.ResetWithContext(ctx)
}

// ResetWithContext deletes every session.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a failed statement.
func (s *Sessions) ResetWithContext(ctx context.Context) error {
	err := s.store.exec(ctx, s.store.db, "DELETE FROM sessions")
	if err != nil {
		return fmt.Errorf("store: reset sessions: %w", err)
	}

	return nil
}

// Set stores a session's data.
//
// Parameters:
//   - key: the session ID.
//   - value: the data.
//   - expiry: how long the session lives, or 0 for no expiry.
//
// Returns:
//   - error: a failed statement.
func (s *Sessions) Set(key string, value []byte, expiry time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), operationTimeout)
	defer cancel()

	return s.SetWithContext(ctx, key, value, expiry)
}

// SetWithContext stores a session's data. It replaces what the session held.
// An empty key or value is ignored.
//
// Parameters:
//   - ctx: cancellation.
//   - key: the session ID.
//   - value: the data.
//   - expiry: how long the session lives, or 0 for no expiry.
//
// Returns:
//   - error: a failed statement.
func (s *Sessions) SetWithContext(ctx context.Context, key string, value []byte, expiry time.Duration) error {
	if key == "" || len(value) == 0 {
		return nil
	}

	var expiresMS int64

	if expiry > 0 {
		expiresMS = s.now().Add(expiry).UnixMilli()
	}

	err := s.store.exec(ctx, s.store.db, `INSERT INTO sessions (key, value, expires_ms) VALUES ($1, $2, $3)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, expires_ms = excluded.expires_ms`,
		key, value, expiresMS)
	if err != nil {
		return fmt.Errorf("store: set session: %w", err)
	}

	return nil
}
