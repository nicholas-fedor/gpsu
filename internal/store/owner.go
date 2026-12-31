// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// NewOwner is the first owner's account as setup makes it.
type NewOwner struct {
	// Created is when it is made.
	Created time.Time

	// Subject is its user's subject.
	Subject string

	// Username names the account.
	Username string

	// Name is the user's display name.
	Name string

	// PasswordHash is the account's Argon2id hash.
	PasswordHash string
}

// owner is the document of the owner setting.
type owner struct {
	// Subject is the owner's subject.
	Subject string `json:"subject"`
}

// ownerSetting names the setting that holds the owner.
const ownerSetting = "owner"

// deleteSetupLink ends a user's setup link. Whoever holds the link could set
// the password of the user, who may own gpsu now.
const deleteSetupLink = "DELETE FROM setup_links WHERE subject = $1"

// eligibleOwner counts a user who may own gpsu. The user is an enabled admin
// with a local account whose password is set.
const eligibleOwner = `SELECT count(*) FROM users u JOIN local_accounts a ON a.subject = u.subject
	WHERE u.subject = $1 AND NOT u.disabled AND a.password_hash <> '' AND
	(u.role_override = 'admin' OR (u.role_override = '' AND u.group_role = 'admin'))`

// Owner errors.
var (
	// ErrOwner reports a change that would leave the owner unable to own
	// gpsu.
	ErrOwner = errors.New("store: the owner must stay an enabled admin")

	// ErrOwnerProtected reports a change to the owner's account by someone
	// else.
	ErrOwnerProtected = errors.New("store: only the owner can change the owner's account")

	// ErrOwnerTarget reports a user who may not own gpsu.
	ErrOwnerTarget = errors.New("store: the owner must be an enabled admin with a local password")

	// ErrNotOwner reports a hand-over by someone who does not own gpsu.
	ErrNotOwner = errors.New("store: only the owner may hand over ownership")

	// ErrOwned reports a claim on gpsu that already has an owner.
	ErrOwned = errors.New("store: gpsu already has an owner")
)

// ClaimOwner makes a user the owner when gpsu has none. Two claims at once
// never both succeed.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - at: when.
//
// Returns:
//   - error: [ErrOwned], [ErrOwnerTarget], or a failed statement.
func (s *Store) ClaimOwner(ctx context.Context, subject string, at time.Time) error {
	return s.inTx(ctx, nil, "claim owner", func(tx *sql.Tx) error {
		return s.claimOwnerIn(ctx, tx, subject, at)
	})
}

// CreateOwner makes the first owner's account and makes them the owner. It
// refuses when gpsu already has an owner. Two setups at once never both
// succeed.
//
// Parameters:
//   - ctx: cancellation.
//   - account: the owner's account.
//
// Returns:
//   - error: [ErrOwned], [ErrTaken], or a failed statement.
func (s *Store) CreateOwner(ctx context.Context, account *NewOwner) error {
	return s.inTx(ctx, nil, "create owner", func(tx *sql.Tx) error {
		err := s.lock(ctx, tx, usersLockKey)
		if err != nil {
			return err
		}

		current, err := s.ownerIn(ctx, tx)
		if err != nil {
			return err
		}

		if current != "" {
			return ErrOwned
		}

		var taken bool

		err = tx.QueryRowContext(ctx, s.dialect.rebind(`SELECT
			EXISTS (SELECT 1 FROM users WHERE subject = $1) OR
			EXISTS (SELECT 1 FROM local_accounts WHERE username = $2)`), account.Subject, account.Username).Scan(&taken)
		if err != nil {
			return fmt.Errorf("check username: %w", err)
		}

		if taken {
			return ErrTaken
		}

		createdMs := account.Created.UnixMilli()

		err = s.exec(ctx, tx, `INSERT INTO users (`+userColumns+`) VALUES ($1, $2, '', '', 'admin', FALSE, 0, $3, $3)`,
			account.Subject, account.Name, createdMs)
		if err != nil {
			return err
		}

		err = s.exec(ctx, tx, `INSERT INTO local_accounts (`+accountColumns+`) VALUES ($1, $2, 'setup', $3, $4, $4)`,
			account.Subject, account.Username, account.PasswordHash, createdMs)
		if err != nil {
			return err
		}

		return s.claimOwnerIn(ctx, tx, account.Subject, account.Created)
	})
}

// EligibleOwners returns every user who may own gpsu. Each is an enabled
// admin with a local password.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []string: their subjects in order.
//   - error: a failed query.
func (s *Store) EligibleOwners(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.subject FROM users u JOIN local_accounts a ON a.subject = u.subject
		WHERE NOT u.disabled AND a.password_hash <> '' AND
		(u.role_override = 'admin' OR (u.role_override = '' AND u.group_role = 'admin')) ORDER BY u.subject`)
	if err != nil {
		return nil, fmt.Errorf("store: list eligible owners: %w", err)
	}

	defer rows.Close()

	var subjects []string

	for rows.Next() {
		var subject string

		err = rows.Scan(&subject)
		if err != nil {
			return nil, fmt.Errorf("store: list eligible owners: %w", err)
		}

		subjects = append(subjects, subject)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: list eligible owners: %w", err)
	}

	return subjects, nil
}

// Owner returns the subject of the user who owns gpsu.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - string: the owner's subject, or "" when gpsu has none.
//   - error: a failed query.
func (s *Store) Owner(ctx context.Context) (string, error) {
	return s.ownerIn(ctx, s.db)
}

// RestoreOwner enables the owner and gives them the admin role. It deletes
// their second factors: their app, passkeys, and recovery codes. It repairs
// an owner who lost access through a change made outside gpsu or lost
// devices.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the owner.
//
// Returns:
//   - error: [ErrNotOwner] for a user who does not own gpsu, [ErrOwnerTarget]
//     for an owner without a local account, or a failed statement.
func (s *Store) RestoreOwner(ctx context.Context, subject string) error {
	return s.inTx(ctx, nil, "restore owner", func(tx *sql.Tx) error {
		err := s.lock(ctx, tx, usersLockKey)
		if err != nil {
			return err
		}

		current, err := s.ownerIn(ctx, tx)
		if err != nil {
			return err
		}

		if current == "" || current != subject {
			return ErrNotOwner
		}

		var local bool

		err = tx.QueryRowContext(ctx, s.dialect.rebind(
			"SELECT EXISTS (SELECT 1 FROM local_accounts WHERE subject = $1)",
		), subject).Scan(&local)
		if err != nil {
			return fmt.Errorf("check account: %w", err)
		}

		if !local {
			return ErrOwnerTarget
		}

		statements := append([]string{
			"UPDATE users SET disabled = FALSE, role_override = 'admin' WHERE subject = $1",
		}, deleteSecondFactors...)

		for _, statement := range statements {
			err = s.exec(ctx, tx, statement, subject)
			if err != nil {
				return err
			}
		}

		return nil
	})
}

// TransferOwner hands ownership from the owner to another user. The new
// owner must be an enabled admin with a local password. A setup link that an
// admin made for them stops working.
//
// Parameters:
//   - ctx: cancellation.
//   - from: the owner handing it over.
//   - to: the new owner.
//   - at: when.
//
// Returns:
//   - error: [ErrNotOwner], [ErrOwnerTarget], or a failed statement.
func (s *Store) TransferOwner(ctx context.Context, from, to string, at time.Time) error {
	return s.inTx(ctx, nil, "transfer owner", func(tx *sql.Tx) error {
		err := s.lock(ctx, tx, usersLockKey)
		if err != nil {
			return err
		}

		current, err := s.ownerIn(ctx, tx)
		if err != nil {
			return err
		}

		if current == "" || current != from {
			return ErrNotOwner
		}

		err = s.requireEligible(ctx, tx, to)
		if err != nil {
			return err
		}

		err = s.exec(ctx, tx, deleteSetupLink, to)
		if err != nil {
			return err
		}

		value, _ := json.Marshal(owner{Subject: to})

		return s.exec(ctx, tx, `UPDATE settings SET value = $2, updated_ms = $3, updated_by = $4 WHERE name = $1`,
			ownerSetting, string(value), at.UnixMilli(), from)
	})
}

// checkOwnerIn reports a change that left the owner unable to own gpsu.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction that made the change.
//   - subject: the user changed.
//
// Returns:
//   - error: [ErrOwner] when the user owns gpsu and no longer may, or a
//     failed query.
func (s *Store) checkOwnerIn(ctx context.Context, tx *sql.Tx, subject string) error {
	current, err := s.ownerIn(ctx, tx)
	if err != nil || current != subject {
		return err
	}

	err = s.requireEligible(ctx, tx, subject)
	if errors.Is(err, ErrOwnerTarget) {
		return ErrOwner
	}

	return err
}

// claimOwnerIn makes a user the owner within a transaction. It inserts the
// owner setting only when none exists. A second claim thus finds it. A setup
// link that an admin made for the user stops working.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - subject: the user.
//   - at: when.
//
// Returns:
//   - error: [ErrOwned], [ErrOwnerTarget], or a failed statement.
func (s *Store) claimOwnerIn(ctx context.Context, tx *sql.Tx, subject string, at time.Time) error {
	err := s.lock(ctx, tx, usersLockKey)
	if err != nil {
		return err
	}

	err = s.requireEligible(ctx, tx, subject)
	if err != nil {
		return err
	}

	value, _ := json.Marshal(owner{Subject: subject})

	result, err := tx.ExecContext(ctx, s.dialect.rebind(`INSERT INTO settings (name, value, updated_ms, updated_by)
		VALUES ($1, $2, $3, $4) ON CONFLICT (name) DO NOTHING`), ownerSetting, string(value), at.UnixMilli(), subject)
	if err != nil {
		return fmt.Errorf("claim owner: %w", err)
	}

	added, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("claim owner: %w", err)
	}

	if added == 0 {
		return ErrOwned
	}

	return s.exec(ctx, tx, deleteSetupLink, subject)
}

// guardOwnerIn refuses a change to the owner's account by someone else. No
// transfer commits between the check and the end of the transaction.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction that makes the change.
//   - actor: who makes the change.
//   - subject: the account to change.
//
// Returns:
//   - error: [ErrOwnerProtected], or a failed query.
func (s *Store) guardOwnerIn(ctx context.Context, tx *sql.Tx, actor, subject string) error {
	if actor == subject {
		return nil
	}

	err := s.lock(ctx, tx, usersLockKey)
	if err != nil {
		return err
	}

	current, err := s.ownerIn(ctx, tx)
	if err != nil {
		return err
	}

	if current == subject {
		return ErrOwnerProtected
	}

	return nil
}

// ownerIn reads the owner through a connection or a transaction.
//
// Parameters:
//   - ctx: cancellation.
//   - querier: the database or a transaction.
//
// Returns:
//   - string: the owner's subject, or "".
//   - error: a failed query or an owner that does not read.
func (s *Store) ownerIn(ctx context.Context, querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
},
) (string, error) {
	var value string

	err := querier.QueryRowContext(ctx, s.dialect.rebind("SELECT value FROM settings WHERE name = $1"),
		ownerSetting).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("store: read owner: %w", err)
	}

	var stored owner

	err = json.Unmarshal([]byte(value), &stored)
	if err != nil {
		return "", fmt.Errorf("store: read owner: %w", err)
	}

	return stored.Subject, nil
}

// requireEligible reports a user who may not own gpsu.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - subject: the user.
//
// Returns:
//   - error: [ErrOwnerTarget] for a user who may not, or a failed query.
func (s *Store) requireEligible(ctx context.Context, tx *sql.Tx, subject string) error {
	var count int

	err := tx.QueryRowContext(ctx, s.dialect.rebind(eligibleOwner), subject).Scan(&count)
	if err != nil {
		return fmt.Errorf("check owner: %w", err)
	}

	if count == 0 {
		return ErrOwnerTarget
	}

	return nil
}
