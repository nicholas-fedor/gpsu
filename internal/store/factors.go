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

// TOTPFactor is a local account's authenticator app.
type TOTPFactor struct {
	// Created is when the secret was made.
	Created time.Time

	// Confirmed is when the user entered a code from the app, or zero while
	// the secret waits to be confirmed.
	Confirmed time.Time

	// LastUsed is when a code was last used, or zero.
	LastUsed time.Time

	// Subject is the account's user.
	Subject string

	// KeyID names the seal key that encrypted the secret.
	KeyID string

	// SealedSecret is the TOTP secret encrypted with the seal key.
	SealedSecret []byte

	// LastStep is the last TOTP step used, or 0.
	LastStep uint64
}

// RecoveryCode is one unused recovery code of a local account.
type RecoveryCode struct {
	// Created is when it was made.
	Created time.Time

	// Subject is the account's user.
	Subject string

	// Hash is the SHA-256 of the code.
	Hash []byte
}

// secondFactorsSchema is the schema that adds the second factors' tables.
const secondFactorsSchema = 2

// totpColumns are a TOTP factor's columns in scanTOTP's order.
const totpColumns = "subject, key_id, sealed_secret, last_step, created_ms, confirmed_ms, last_used_ms"

// deleteSecondFactors are the statements that delete an account's
// authenticator app, passkeys, and recovery codes. Each takes the account's
// subject.
var deleteSecondFactors = []string{
	"DELETE FROM totp_factors WHERE subject = $1", "DELETE FROM passkeys WHERE subject = $1",
	"DELETE FROM passkey_handles WHERE subject = $1", "DELETE FROM recovery_codes WHERE subject = $1",
}

// ErrConfirmed reports a new authenticator app for an account that has one.
var ErrConfirmed = errors.New("store: the account already has an authenticator app")

// ConfirmTOTP confirms an account's authenticator app with the step of its
// first code. It replaces the account's recovery codes in the same
// transaction.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - step: the step of the code entered.
//   - at: when.
//   - codes: the SHA-256 of each new recovery code.
//
// Returns:
//   - error: [ErrNotFound] without a secret waiting to be confirmed, or a
//     failed statement.
func (s *Store) ConfirmTOTP(ctx context.Context, subject string, step uint64, at time.Time, codes [][]byte) error {
	return s.inTx(ctx, nil, "confirm totp", func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, s.dialect.rebind(`UPDATE totp_factors SET confirmed_ms = $2,
			last_step = $3, last_used_ms = $2 WHERE subject = $1 AND confirmed_ms = 0`),
			subject, at.UnixMilli(), int64(step)) //nolint:gosec // A TOTP step fits in an int64.
		if err != nil {
			return fmt.Errorf("confirm totp: %w", err)
		}

		err = requireRow(result)
		if err != nil {
			return err
		}

		return s.replaceCodesIn(ctx, tx, subject, at, codes)
	})
}

// DeleteSecondFactors deletes an account's authenticator app, passkeys, and
// recovery codes.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who deletes them.
//   - subject: the account's user.
//
// Returns:
//   - error: [ErrOwnerProtected] for the owner's factors deleted by someone
//     else, or a failed statement.
func (s *Store) DeleteSecondFactors(ctx context.Context, actor, subject string) error {
	return s.inTx(ctx, nil, "delete second factors", func(tx *sql.Tx) error {
		err := s.guardOwnerIn(ctx, tx, actor, subject)
		if err != nil {
			return err
		}

		for _, statement := range deleteSecondFactors {
			err = s.exec(ctx, tx, statement, subject)
			if err != nil {
				return err
			}
		}

		return nil
	})
}

// PutPendingTOTP keeps a new authenticator app's secret until the user
// confirms it. It replaces a secret that waits to be confirmed.
//
// Parameters:
//   - ctx: cancellation.
//   - factor: the account's user, its sealed secret, and when it was made.
//
// Returns:
//   - error: [ErrConfirmed] for an account with a confirmed app, or a failed
//     statement.
func (s *Store) PutPendingTOTP(ctx context.Context, factor *TOTPFactor) error {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind(`INSERT INTO totp_factors (subject, key_id,
		sealed_secret, created_ms) VALUES ($1, $2, $3, $4)
		ON CONFLICT (subject) DO UPDATE SET key_id = excluded.key_id, sealed_secret = excluded.sealed_secret,
			created_ms = excluded.created_ms, last_step = 0 WHERE totp_factors.confirmed_ms = 0`),
		factor.Subject, factor.KeyID, factor.SealedSecret, factor.Created.UnixMilli())
	if err != nil {
		return fmt.Errorf("store: put totp: %w", err)
	}

	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: put totp: %w", err)
	}

	if changed == 0 {
		return ErrConfirmed
	}

	return nil
}

// RecoveryCodesLeft counts an account's unused recovery codes.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//
// Returns:
//   - int: the count.
//   - error: a failed query.
func (s *Store) RecoveryCodesLeft(ctx context.Context, subject string) (int, error) {
	var left int

	err := s.db.QueryRowContext(ctx, s.dialect.rebind("SELECT count(*) FROM recovery_codes WHERE subject = $1"),
		subject).Scan(&left)
	if err != nil {
		return 0, fmt.Errorf("store: count recovery codes: %w", err)
	}

	return left, nil
}

// ReplaceRecoveryCodes replaces an account's recovery codes.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - at: when.
//   - codes: the SHA-256 of each new code.
//
// Returns:
//   - error: a failed statement.
func (s *Store) ReplaceRecoveryCodes(ctx context.Context, subject string, at time.Time, codes [][]byte) error {
	return s.inTx(ctx, nil, "replace recovery codes", func(tx *sql.Tx) error {
		return s.replaceCodesIn(ctx, tx, subject, at, codes)
	})
}

// ResealTOTP replaces an authenticator app's encrypted secret. It runs after
// the seal key changed.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - keyID: the key that encrypted the new copy.
//   - sealed: the new copy.
//
// Returns:
//   - error: a failed statement.
func (s *Store) ResealTOTP(ctx context.Context, subject, keyID string, sealed []byte) error {
	err := s.exec(ctx, s.db, "UPDATE totp_factors SET key_id = $2, sealed_secret = $3 WHERE subject = $1",
		subject, keyID, sealed)
	if err != nil {
		return fmt.Errorf("store: reseal totp: %w", err)
	}

	return nil
}

// TOTP returns an account's authenticator app.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//
// Returns:
//   - TOTPFactor: the app.
//   - bool: false when the account has none.
//   - error: a failed query.
func (s *Store) TOTP(ctx context.Context, subject string) (TOTPFactor, bool, error) {
	factor, err := scanTOTP(s.db.QueryRowContext(ctx, s.dialect.rebind(
		"SELECT "+totpColumns+" FROM totp_factors WHERE subject = $1",
	), subject))
	if errors.Is(err, sql.ErrNoRows) {
		return TOTPFactor{}, false, nil
	}

	if err != nil {
		return TOTPFactor{}, false, fmt.Errorf("store: read totp: %w", err)
	}

	return factor, true, nil
}

// TOTPFactors returns every authenticator app.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []TOTPFactor: the apps by subject.
//   - error: a failed query.
func (s *Store) TOTPFactors(ctx context.Context) ([]TOTPFactor, error) {
	var factors []TOTPFactor

	err := readRows(ctx, s.db, "SELECT "+totpColumns+" FROM totp_factors ORDER BY subject", func(rows *sql.Rows) error {
		factor, err := scanTOTP(rows)

		factors = append(factors, factor)

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("store: list totp: %w", err)
	}

	return factors, nil
}

// UseRecoveryCode uses up a recovery code.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - hash: the SHA-256 of the code.
//
// Returns:
//   - bool: true when the code was unused.
//   - error: a failed statement.
func (s *Store) UseRecoveryCode(ctx context.Context, subject string, hash []byte) (bool, error) {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind(
		"DELETE FROM recovery_codes WHERE subject = $1 AND code_hash = $2",
	), subject, hash)
	if err != nil {
		return false, fmt.Errorf("store: use recovery code: %w", err)
	}

	used, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: use recovery code: %w", err)
	}

	return used == 1, nil
}

// UseTOTPStep records a confirmed app's code as used. Two uses of one step
// never both succeed.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - step: the step of the code.
//   - at: when.
//
// Returns:
//   - bool: true when the step was after the last one used.
//   - error: a failed statement.
func (s *Store) UseTOTPStep(ctx context.Context, subject string, step uint64, at time.Time) (bool, error) {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind(`UPDATE totp_factors SET last_step = $2,
		last_used_ms = $3 WHERE subject = $1 AND confirmed_ms > 0 AND last_step < $2`),
		subject, int64(step), at.UnixMilli()) //nolint:gosec // A TOTP step fits in an int64.
	if err != nil {
		return false, fmt.Errorf("store: use totp: %w", err)
	}

	used, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: use totp: %w", err)
	}

	return used == 1, nil
}

// replaceCodesIn replaces an account's recovery codes in a transaction.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - subject: the account's user.
//   - at: when.
//   - codes: the SHA-256 of each new code.
//
// Returns:
//   - error: a failed statement.
func (s *Store) replaceCodesIn(ctx context.Context, tx *sql.Tx, subject string, at time.Time, codes [][]byte) error {
	err := s.exec(ctx, tx, "DELETE FROM recovery_codes WHERE subject = $1", subject)
	if err != nil {
		return err
	}

	for _, hash := range codes {
		err = s.exec(ctx, tx, "INSERT INTO recovery_codes (subject, code_hash, created_ms) VALUES ($1, $2, $3)",
			subject, hash, at.UnixMilli())
		if err != nil {
			return err
		}
	}

	return nil
}

// scanTOTP reads a TOTP factor's columns.
//
// Parameters:
//   - row: a row from a query that selects totpColumns.
//
// Returns:
//   - TOTPFactor: the factor.
//   - error: a failed scan.
func scanTOTP(row interface{ Scan(dest ...any) error }) (TOTPFactor, error) {
	var (
		factor                             TOTPFactor
		step                               int64
		createdMS, confirmedMS, lastUsedMS int64
	)

	err := row.Scan(&factor.Subject, &factor.KeyID, &factor.SealedSecret, &step, &createdMS, &confirmedMS,
		&lastUsedMS)
	if err != nil {
		return TOTPFactor{}, err //nolint:wrapcheck // Each caller wraps it with what it read.
	}

	factor.LastStep = uint64(step) //nolint:gosec // A stored step is never negative.
	factor.Created = time.UnixMilli(createdMS)
	factor.Confirmed, factor.LastUsed = timeOrZero(confirmedMS), timeOrZero(lastUsedMS)

	return factor, nil
}
