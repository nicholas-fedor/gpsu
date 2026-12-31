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

// Login is a browser session or a command-line sign-in.
type Login struct {
	// Created is when it began.
	Created time.Time

	// LastSeen is when it was last used. It is exact to within a minute.
	LastSeen time.Time

	// Expires is when it ends.
	Expires time.Time

	// ID identifies it. It is random. It is not the session cookie.
	ID string

	// Subject is the user.
	Subject string

	// Kind is [LoginBrowser] or [LoginCLI].
	Kind string

	// Issuer is the issuer that vouched for the user.
	Issuer string

	// LoginKey groups a command-line sign-in's refreshed tokens.
	LoginKey string

	// UserAgent is the client's User-Agent when it began.
	UserAgent string

	// Address is the client's address when it began.
	Address string

	// Revoked reports a login ended by the user or an admin.
	Revoked bool
}

// Login kinds.
const (
	// LoginBrowser is a browser session.
	LoginBrowser = "browser"

	// LoginCLI is a command-line sign-in.
	LoginCLI = "cli"
)

// loginColumns are a login's columns in Login's scan order.
const loginColumns = `id, subject, kind, issuer, login_key, user_agent, address, created_ms, last_seen_ms,
	expires_ms, revoked`

// CLILogin records a command-line sign-in when its token is used. It creates
// the login on first sight. Otherwise it extends the login's expiry to the
// token's.
//
// Parameters:
//   - ctx: cancellation.
//   - login: the login. Its fresh ID is used only when it is new.
//   - now: the current time.
//
// Returns:
//   - Login: the login as stored. It may be revoked.
//   - error: a failed statement.
func (s *Store) CLILogin(ctx context.Context, login *Login, now time.Time) (Login, error) {
	err := s.exec(ctx, s.db, `INSERT INTO logins (id, subject, kind, issuer, login_key, user_agent, address,
		created_ms, last_seen_ms, expires_ms) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8, $9)
		ON CONFLICT DO NOTHING`,
		login.ID, login.Subject, LoginCLI, login.Issuer, login.LoginKey, login.UserAgent, login.Address,
		now.UnixMilli(), login.Expires.UnixMilli())
	if err != nil {
		return Login{}, fmt.Errorf("store: create login: %w", err)
	}

	err = s.exec(ctx, s.db, `UPDATE logins SET last_seen_ms = $5,
			expires_ms = CASE WHEN expires_ms < $6 THEN $6 ELSE expires_ms END
		WHERE subject = $1 AND issuer = $2 AND login_key = $3 AND kind = $4
			AND (last_seen_ms < $7 OR expires_ms < $6)`,
		login.Subject, login.Issuer, login.LoginKey, LoginCLI, now.UnixMilli(), login.Expires.UnixMilli(),
		now.Add(-seenEvery).UnixMilli())
	if err != nil {
		return Login{}, fmt.Errorf("store: refresh login: %w", err)
	}

	stored, err := scanLogin(s.db.QueryRowContext(ctx, s.dialect.rebind("SELECT "+loginColumns+
		" FROM logins WHERE subject = $1 AND issuer = $2 AND login_key = $3 AND kind = $4"),
		login.Subject, login.Issuer, login.LoginKey, LoginCLI))
	if err != nil {
		return Login{}, fmt.Errorf("store: read login: %w", err)
	}

	return stored, nil
}

// CreateLogin records a new browser session.
//
// Parameters:
//   - ctx: cancellation.
//   - login: the login.
//
// Returns:
//   - error: a failed statement.
func (s *Store) CreateLogin(ctx context.Context, login *Login) error {
	err := s.exec(ctx, s.db, `INSERT INTO logins (id, subject, kind, issuer, login_key, user_agent, address,
		created_ms, last_seen_ms, expires_ms) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8, $9)`,
		login.ID, login.Subject, login.Kind, login.Issuer, login.LoginKey, login.UserAgent, login.Address,
		login.Created.UnixMilli(), login.Expires.UnixMilli())
	if err != nil {
		return fmt.Errorf("store: create login: %w", err)
	}

	return nil
}

// Login returns a login.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the login's ID.
//
// Returns:
//   - Login: the login. It may be revoked or expired.
//   - bool: false when there is no such login.
//   - error: a failed query.
func (s *Store) Login(ctx context.Context, id string) (Login, bool, error) {
	login, err := scanLogin(s.db.QueryRowContext(ctx, s.dialect.rebind(
		"SELECT "+loginColumns+" FROM logins WHERE id = $1",
	), id))
	if errors.Is(err, sql.ErrNoRows) {
		return Login{}, false, nil
	}

	if err != nil {
		return Login{}, false, fmt.Errorf("store: read login: %w", err)
	}

	return login, true, nil
}

// Logins returns a user's logins that are neither revoked nor expired. They
// come newest first.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - now: the current time.
//
// Returns:
//   - []Login: the logins.
//   - error: a failed query.
func (s *Store) Logins(ctx context.Context, subject string, now time.Time) ([]Login, error) {
	rows, err := s.db.QueryContext(ctx, s.dialect.rebind("SELECT "+loginColumns+
		" FROM logins WHERE subject = $1 AND NOT revoked AND expires_ms > $2 ORDER BY created_ms DESC"),
		subject, now.UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("store: query logins: %w", err)
	}

	defer rows.Close()

	logins := []Login{}

	for rows.Next() {
		login, scanErr := scanLogin(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: read logins: %w", scanErr)
		}

		logins = append(logins, login)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read logins: %w", err)
	}

	return logins, nil
}

// RevokeLogin ends one of a user's logins.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who revokes it.
//   - subject: the login's user.
//   - id: the login's ID.
//
// Returns:
//   - string: the login's kind.
//   - error: [ErrOwnerProtected] for the owner's login when someone else
//     revokes it, [ErrNotFound] for a login that is not the user's, or a failed
//     statement.
func (s *Store) RevokeLogin(ctx context.Context, actor, subject, id string) (string, error) {
	var kind string

	err := s.inTx(ctx, nil, "revoke login", func(tx *sql.Tx) error {
		err := s.guardOwnerIn(ctx, tx, actor, subject)
		if err != nil {
			return err
		}

		err = tx.QueryRowContext(ctx, s.dialect.rebind(
			"UPDATE logins SET revoked = TRUE WHERE id = $1 AND subject = $2 RETURNING kind",
		), id, subject).Scan(&kind)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("update login: %w", err)
		}

		return nil
	})
	if err != nil {
		return "", err
	}

	return kind, nil
}

// TouchLogin records that a login was used and when it now ends. It writes
// at most once per minute.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the login's ID.
//   - now: the current time.
//   - expires: when the login ends after this use.
//
// Returns:
//   - error: a failed statement.
func (s *Store) TouchLogin(ctx context.Context, id string, now, expires time.Time) error {
	err := s.exec(ctx, s.db,
		"UPDATE logins SET last_seen_ms = $2, expires_ms = $4 WHERE id = $1 AND last_seen_ms < $3",
		id, now.UnixMilli(), now.Add(-seenEvery).UnixMilli(), expires.UnixMilli())
	if err != nil {
		return fmt.Errorf("store: touch login: %w", err)
	}

	return nil
}

// ExpireBrowserLogins sets when each browser login that has not ended ends.
// It runs after the session limits change. A shorter limit then ends a login
// at once.
//
// Parameters:
//   - ctx: cancellation.
//   - expiry: when a login ends from when it began and when it was last used.
//
// Returns:
//   - error: a failed query or statement.
func (s *Store) ExpireBrowserLogins(ctx context.Context, expiry func(created, lastSeen time.Time) time.Time) error {
	return s.inTx(ctx, nil, "expire browser logins", func(tx *sql.Tx) error {
		ends, err := s.browserLoginEnds(ctx, tx, expiry)
		if err != nil {
			return err
		}

		for id, end := range ends {
			err = s.exec(ctx, tx, "UPDATE logins SET expires_ms = $2 WHERE id = $1", id, end)
			if err != nil {
				return err
			}
		}

		return nil
	})
}

// browserLoginEnds works out when each browser login that has not ended
// ends. Its rows close before the transaction changes them.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - expiry: when a login ends from when it began and when it was last used.
//
// Returns:
//   - map[string]int64: each login's end in Unix milliseconds by its ID.
//   - error: a failed query.
func (s *Store) browserLoginEnds(
	ctx context.Context, tx *sql.Tx, expiry func(created, lastSeen time.Time) time.Time,
) (map[string]int64, error) {
	rows, err := tx.QueryContext(ctx, s.dialect.rebind(
		"SELECT id, created_ms, last_seen_ms FROM logins WHERE kind = $1 AND NOT revoked",
	), LoginBrowser)
	if err != nil {
		return nil, fmt.Errorf("list browser logins: %w", err)
	}

	defer rows.Close()

	ends := map[string]int64{}

	for rows.Next() {
		var (
			id                    string
			createdMS, lastSeenMS int64
		)

		err = rows.Scan(&id, &createdMS, &lastSeenMS)
		if err != nil {
			return nil, fmt.Errorf("read browser login: %w", err)
		}

		ends[id] = expiry(time.UnixMilli(createdMS), time.UnixMilli(lastSeenMS)).UnixMilli()
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("list browser logins: %w", err)
	}

	return ends, nil
}

// scanLogin reads a login's columns.
//
// Parameters:
//   - row: a row from a query that selects loginColumns.
//
// Returns:
//   - Login: the login.
//   - error: a failed scan.
func scanLogin(row interface{ Scan(dest ...any) error }) (Login, error) {
	var (
		login                            Login
		createdMS, lastSeenMS, expiresMS int64
	)

	err := row.Scan(&login.ID, &login.Subject, &login.Kind, &login.Issuer, &login.LoginKey, &login.UserAgent,
		&login.Address, &createdMS, &lastSeenMS, &expiresMS, &login.Revoked)
	if err != nil {
		return Login{}, err //nolint:wrapcheck // Callers add the context.
	}

	login.Created, login.LastSeen = time.UnixMilli(createdMS), time.UnixMilli(lastSeenMS)
	login.Expires = time.UnixMilli(expiresMS)

	return login, nil
}
