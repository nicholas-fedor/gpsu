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

// Passkey is one passkey of a local account.
type Passkey struct {
	// Created is when it was added.
	Created time.Time

	// LastUsed is when it last signed in, or zero.
	LastUsed time.Time

	// Subject is the account's user.
	Subject string

	// Name is what the user calls it.
	Name string

	// KeyID names the seal key that encrypted the credential.
	KeyID string

	// ID is the credential ID.
	ID []byte

	// SealedCredential is the WebAuthn credential record encrypted with the
	// seal key.
	SealedCredential []byte
}

// PasskeyHandle is the WebAuthn user handle of a local account.
type PasskeyHandle struct {
	// Subject is the account's user.
	Subject string

	// Handle is the user handle.
	Handle []byte
}

// passkeysSchema is the schema that adds the passkeys' tables.
const passkeysSchema = 3

// passkeyColumns are a passkey's columns in scanPasskey's order.
const passkeyColumns = "id, subject, name, key_id, sealed_credential, created_ms, last_used_ms"

// dropCodesWithoutFactor deletes an account's recovery codes once it has no
// confirmed app and no passkey. It takes the account's subject.
const dropCodesWithoutFactor = `DELETE FROM recovery_codes WHERE subject = $1
	AND NOT EXISTS (SELECT 1 FROM totp_factors WHERE subject = $1 AND confirmed_ms > 0)
	AND NOT EXISTS (SELECT 1 FROM passkeys WHERE subject = $1)`

// AccountPasskeys returns an account's passkeys.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//
// Returns:
//   - []Passkey: the passkeys, oldest first.
//   - error: a failed query.
func (s *Store) AccountPasskeys(ctx context.Context, subject string) ([]Passkey, error) {
	passkeys, err := s.passkeysWhere(ctx, "WHERE subject = $1 ORDER BY created_ms, id", subject)
	if err != nil {
		return nil, fmt.Errorf("store: list passkeys: %w", err)
	}

	return passkeys, nil
}

// AddPasskey adds a passkey. New recovery codes replace the account's own in
// the same transaction.
//
// Parameters:
//   - ctx: cancellation.
//   - passkey: the passkey.
//   - codes: the SHA-256 of each new recovery code, or nil to keep the
//     account's codes.
//
// Returns:
//   - error: a failed statement, such as a credential ID already added.
func (s *Store) AddPasskey(ctx context.Context, passkey *Passkey, codes [][]byte) error {
	return s.inTx(ctx, nil, "add passkey", func(tx *sql.Tx) error {
		err := s.exec(ctx, tx, "INSERT INTO passkeys ("+passkeyColumns+") VALUES ($1, $2, $3, $4, $5, $6, $7)",
			passkey.ID, passkey.Subject, passkey.Name, passkey.KeyID, passkey.SealedCredential,
			passkey.Created.UnixMilli(), unixMilliOrZero(passkey.LastUsed))
		if err != nil || codes == nil {
			return err
		}

		return s.replaceCodesIn(ctx, tx, passkey.Subject, passkey.Created, codes)
	})
}

// DeletePasskey deletes one of an account's passkeys. The account's recovery
// codes go too once it has no app and no passkey.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - id: the credential ID.
//
// Returns:
//   - error: [ErrNotFound] for a passkey the account lacks, or a failed
//     statement.
func (s *Store) DeletePasskey(ctx context.Context, subject string, id []byte) error {
	return s.inTx(ctx, nil, "delete passkey", func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, s.dialect.rebind("DELETE FROM passkeys WHERE subject = $1 AND id = $2"),
			subject, id)
		if err != nil {
			return fmt.Errorf("delete passkey: %w", err)
		}

		err = requireRow(result)
		if err != nil {
			return err
		}

		return s.exec(ctx, tx, dropCodesWithoutFactor, subject)
	})
}

// DeleteTOTP deletes an account's authenticator app. The account's recovery
// codes go too once it has no passkey.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//
// Returns:
//   - error: a failed statement.
func (s *Store) DeleteTOTP(ctx context.Context, subject string) error {
	return s.inTx(ctx, nil, "delete totp", func(tx *sql.Tx) error {
		err := s.exec(ctx, tx, "DELETE FROM totp_factors WHERE subject = $1", subject)
		if err != nil {
			return err
		}

		return s.exec(ctx, tx, dropCodesWithoutFactor, subject)
	})
}

// Passkey returns a passkey by its credential ID.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the credential ID.
//
// Returns:
//   - Passkey: the passkey.
//   - bool: false when no account has it.
//   - error: a failed query.
func (s *Store) Passkey(ctx context.Context, id []byte) (Passkey, bool, error) {
	passkey, err := scanPasskey(s.db.QueryRowContext(ctx, s.dialect.rebind(
		"SELECT "+passkeyColumns+" FROM passkeys WHERE id = $1",
	), id))
	if errors.Is(err, sql.ErrNoRows) {
		return Passkey{}, false, nil
	}

	if err != nil {
		return Passkey{}, false, fmt.Errorf("store: read passkey: %w", err)
	}

	return passkey, true, nil
}

// PasskeyHandle returns an account's WebAuthn user handle. It keeps the
// handle given when the account has none yet.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - fresh: the handle to keep when the account has none.
//
// Returns:
//   - []byte: the account's handle.
//   - error: a failed statement or query.
func (s *Store) PasskeyHandle(ctx context.Context, subject string, fresh []byte) ([]byte, error) {
	var handle []byte

	err := s.inTx(ctx, nil, "passkey handle", func(tx *sql.Tx) error {
		err := s.exec(ctx, tx, `INSERT INTO passkey_handles (subject, handle) VALUES ($1, $2)
			ON CONFLICT (subject) DO NOTHING`, subject, fresh)
		if err != nil {
			return err
		}

		return tx.QueryRowContext(ctx, s.dialect.rebind("SELECT handle FROM passkey_handles WHERE subject = $1"),
			subject).Scan(&handle)
	})
	if err != nil {
		return nil, err
	}

	return handle, nil
}

// Passkeys returns every passkey.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []Passkey: the passkeys by subject.
//   - error: a failed query.
func (s *Store) Passkeys(ctx context.Context) ([]Passkey, error) {
	passkeys, err := s.passkeysWhere(ctx, "ORDER BY subject, created_ms, id")
	if err != nil {
		return nil, fmt.Errorf("store: list passkeys: %w", err)
	}

	return passkeys, nil
}

// RenamePasskey renames one of an account's passkeys.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - id: the credential ID.
//   - name: the new name.
//
// Returns:
//   - error: [ErrNotFound] for a passkey the account lacks, or a failed
//     statement.
func (s *Store) RenamePasskey(ctx context.Context, subject string, id []byte, name string) error {
	result, err := s.db.ExecContext(ctx,
		s.dialect.rebind("UPDATE passkeys SET name = $3 WHERE subject = $1 AND id = $2"), subject, id, name)
	if err != nil {
		return fmt.Errorf("store: rename passkey: %w", err)
	}

	return requireRow(result)
}

// ResealPasskey replaces a passkey's encrypted credential record. A sign-in
// changes its sign count. A new seal key encrypts it again.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the credential ID.
//   - keyID: the key that encrypted the new copy.
//   - sealed: the new copy.
//   - used: when it signed in, or zero for a new key alone.
//
// Returns:
//   - error: a failed statement.
func (s *Store) ResealPasskey(ctx context.Context, id []byte, keyID string, sealed []byte, used time.Time) error {
	// PostgreSQL types a parameter compared with an integer literal as an
	// integer of 32 bits (PostgreSQL 18, section 10.2, step 2.a). A sign-in
	// time in milliseconds needs 64 bits. The cast gives $4 that type.
	err := s.exec(ctx, s.db, `UPDATE passkeys SET key_id = $2, sealed_credential = $3,
		last_used_ms = CASE WHEN CAST($4 AS BIGINT) > 0 THEN CAST($4 AS BIGINT) ELSE last_used_ms END
		WHERE id = $1`,
		id, keyID, sealed, unixMilliOrZero(used))
	if err != nil {
		return fmt.Errorf("store: reseal passkey: %w", err)
	}

	return nil
}

// SubjectOfHandle returns the account a WebAuthn user handle belongs to.
//
// Parameters:
//   - ctx: cancellation.
//   - handle: the user handle.
//
// Returns:
//   - string: the account's user.
//   - bool: false for a handle no account has.
//   - error: a failed query.
func (s *Store) SubjectOfHandle(ctx context.Context, handle []byte) (string, bool, error) {
	var subject string

	err := s.db.QueryRowContext(ctx, s.dialect.rebind("SELECT subject FROM passkey_handles WHERE handle = $1"),
		handle).Scan(&subject)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}

	if err != nil {
		return "", false, fmt.Errorf("store: find passkey handle: %w", err)
	}

	return subject, true, nil
}

// passkeysWhere reads the passkeys a clause picks.
//
// Parameters:
//   - ctx: cancellation.
//   - clause: the WHERE and ORDER BY clauses.
//   - args: the clause's arguments.
//
// Returns:
//   - []Passkey: the passkeys.
//   - error: a failed query.
func (s *Store) passkeysWhere(ctx context.Context, clause string, args ...any) ([]Passkey, error) {
	var passkeys []Passkey

	err := readRows(ctx, s.db, s.dialect.rebind("SELECT "+passkeyColumns+" FROM passkeys "+clause),
		func(rows *sql.Rows) error {
			passkey, err := scanPasskey(rows)

			passkeys = append(passkeys, passkey)

			return err
		}, args...)

	return passkeys, err
}

// scanPasskey reads a passkey's columns.
//
// Parameters:
//   - row: a row from a query that selects passkeyColumns.
//
// Returns:
//   - Passkey: the passkey.
//   - error: a failed scan.
func scanPasskey(row interface{ Scan(dest ...any) error }) (Passkey, error) {
	var (
		passkey               Passkey
		createdMS, lastUsedMS int64
	)

	err := row.Scan(&passkey.ID, &passkey.Subject, &passkey.Name, &passkey.KeyID, &passkey.SealedCredential,
		&createdMS, &lastUsedMS)
	if err != nil {
		return Passkey{}, err //nolint:wrapcheck // Each caller wraps it with what it read.
	}

	passkey.Created, passkey.LastUsed = time.UnixMilli(createdMS), timeOrZero(lastUsedMS)

	return passkey, nil
}
