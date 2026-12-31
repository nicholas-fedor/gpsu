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

// Token is a personal API token. Only its secret's hash is stored.
type Token struct {
	// Created is when it was created.
	Created time.Time

	// Expires is when it ends.
	Expires time.Time

	// LastUsed is when it was last used. It is exact to within a minute. It
	// is zero for never.
	LastUsed time.Time

	// ID identifies it. It is the token's public part.
	ID string

	// Subject is its owner.
	Subject string

	// Name is what its owner called it.
	Name string

	// SecretHash is the SHA-256 of its secret.
	SecretHash []byte
}

// tokenColumns are a token's columns in Token's scan order.
const tokenColumns = "id, subject, name, secret_hash, created_ms, expires_ms, last_used_ms"

// CreateToken stores a new token.
//
// Parameters:
//   - ctx: cancellation.
//   - token: the token.
//
// Returns:
//   - error: a failed statement.
func (s *Store) CreateToken(ctx context.Context, token *Token) error {
	err := s.exec(ctx, s.db, `INSERT INTO api_tokens (id, subject, name, secret_hash, created_ms, expires_ms)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		token.ID, token.Subject, token.Name, token.SecretHash, token.Created.UnixMilli(), token.Expires.UnixMilli())
	if err != nil {
		return fmt.Errorf("store: create token: %w", err)
	}

	return nil
}

// DeleteToken deletes one of a user's tokens.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who deletes it.
//   - subject: the token's user.
//   - id: the token's ID.
//
// Returns:
//   - string: the token's name.
//   - error: [ErrOwnerProtected] for the owner's token when someone else
//     deletes it, [ErrNotFound] for a token that is not the user's, or a failed
//     statement.
func (s *Store) DeleteToken(ctx context.Context, actor, subject, id string) (string, error) {
	var name string

	err := s.inTx(ctx, nil, "delete token", func(tx *sql.Tx) error {
		err := s.guardOwnerIn(ctx, tx, actor, subject)
		if err != nil {
			return err
		}

		err = tx.QueryRowContext(ctx, s.dialect.rebind(
			"DELETE FROM api_tokens WHERE id = $1 AND subject = $2 RETURNING name",
		), id, subject).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("delete row: %w", err)
		}

		return nil
	})
	if err != nil {
		return "", err
	}

	return name, nil
}

// Token returns a token.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the token's ID.
//
// Returns:
//   - Token: the token. It may be expired.
//   - bool: false when there is no such token.
//   - error: a failed query.
func (s *Store) Token(ctx context.Context, id string) (Token, bool, error) {
	token, err := scanToken(s.db.QueryRowContext(ctx, s.dialect.rebind(
		"SELECT "+tokenColumns+" FROM api_tokens WHERE id = $1",
	), id))
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, false, nil
	}

	if err != nil {
		return Token{}, false, fmt.Errorf("store: read token: %w", err)
	}

	return token, true, nil
}

// Tokens returns a user's tokens that have not expired. They come newest
// first.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - now: the current time.
//
// Returns:
//   - []Token: the tokens.
//   - error: a failed query.
func (s *Store) Tokens(ctx context.Context, subject string, now time.Time) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx, s.dialect.rebind("SELECT "+tokenColumns+
		" FROM api_tokens WHERE subject = $1 AND expires_ms > $2 ORDER BY created_ms DESC"),
		subject, now.UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("store: query tokens: %w", err)
	}

	defer rows.Close()

	tokens := []Token{}

	for rows.Next() {
		token, scanErr := scanToken(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: read tokens: %w", scanErr)
		}

		tokens = append(tokens, token)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read tokens: %w", err)
	}

	return tokens, nil
}

// TouchToken records that a token was used. It writes at most once per
// minute.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the token's ID.
//   - now: the current time.
//
// Returns:
//   - error: a failed statement.
func (s *Store) TouchToken(ctx context.Context, id string, now time.Time) error {
	err := s.exec(ctx, s.db, "UPDATE api_tokens SET last_used_ms = $2 WHERE id = $1 AND last_used_ms < $3",
		id, now.UnixMilli(), now.Add(-seenEvery).UnixMilli())
	if err != nil {
		return fmt.Errorf("store: touch token: %w", err)
	}

	return nil
}

// scanToken reads a token's columns.
//
// Parameters:
//   - row: a row from a query that selects tokenColumns.
//
// Returns:
//   - Token: the token.
//   - error: a failed scan.
func scanToken(row interface{ Scan(dest ...any) error }) (Token, error) {
	var (
		token                            Token
		createdMS, expiresMS, lastUsedMS int64
	)

	err := row.Scan(&token.ID, &token.Subject, &token.Name, &token.SecretHash, &createdMS, &expiresMS, &lastUsedMS)
	if err != nil {
		return Token{}, err //nolint:wrapcheck // Callers add the context.
	}

	token.Created, token.Expires = time.UnixMilli(createdMS), time.UnixMilli(expiresMS)

	if lastUsedMS != 0 {
		token.LastUsed = time.UnixMilli(lastUsedMS)
	}

	return token, nil
}
