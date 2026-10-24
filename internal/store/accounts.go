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

// Account is a local account.
type Account struct {
	// Created is when it was added.
	Created time.Time

	// Changed is when its password was last set, or zero before setup.
	Changed time.Time

	// Subject is its user's subject.
	Subject string

	// Username names it.
	Username string

	// CreatedBy is the subject of the admin who added it. It is "setup" for
	// the owner's setup or "configuration file" for an imported account.
	CreatedBy string

	// PasswordHash is its Argon2id hash, or "" before setup.
	PasswordHash string
}

// SetupLink is a one-time link that sets a local account's password.
type SetupLink struct {
	// Created is when it was made.
	Created time.Time

	// Expires is when it stops working.
	Expires time.Time

	// Subject is the account's subject.
	Subject string

	// SecretHash is the SHA-256 of the link's secret.
	SecretHash []byte
}

// NewAccount is what adding a local account stores.
type NewAccount struct {
	// Account is the account. Its password hash is "".
	Account Account

	// Name is its user's display name.
	Name string

	// Role is the role set in gpsu for its user.
	Role string

	// Link is its first setup link.
	Link SetupLink
}

// accountColumns are an account's columns in scanAccount's order.
const accountColumns = "subject, username, created_by, password_hash, created_ms, changed_ms"

// ErrTaken reports a username or subject that another user already has.
var ErrTaken = errors.New("store: the username is taken")

// Account returns a local account by username.
//
// Parameters:
//   - ctx: cancellation.
//   - username: the username.
//
// Returns:
//   - Account: the account.
//   - bool: false when no account has the username.
//   - error: a failed query.
func (s *Store) Account(ctx context.Context, username string) (Account, bool, error) {
	return s.accountBy(ctx, "username", username)
}

// AccountOf returns a user's local account.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//
// Returns:
//   - Account: the account.
//   - bool: false when the user has no local account here.
//   - error: a failed query.
func (s *Store) AccountOf(ctx context.Context, subject string) (Account, bool, error) {
	return s.accountBy(ctx, "subject", subject)
}

// Accounts returns every local account by username.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []Account: the accounts.
//   - error: a failed query.
func (s *Store) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+accountColumns+" FROM local_accounts ORDER BY username")
	if err != nil {
		return nil, fmt.Errorf("store: read accounts: %w", err)
	}

	defer rows.Close()

	var accounts []Account

	for rows.Next() {
		account, scanErr := scanAccount(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: read account: %w", scanErr)
		}

		accounts = append(accounts, account)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read accounts: %w", err)
	}

	return accounts, nil
}

// ChangePassword sets a local account's password. Every other login of its
// user is revoked. The login that made the change stays signed in.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - passwordHash: the new Argon2id hash.
//   - now: the current time.
//   - keep: the login that stays signed in, or "".
//
// Returns:
//   - error: [ErrNotFound] for a user without a local account, or a failed
//     statement.
func (s *Store) ChangePassword(ctx context.Context, subject, passwordHash string, now time.Time, keep string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}

	err = s.setPassword(ctx, tx, subject, passwordHash, now)
	if err == nil {
		err = s.exec(ctx, tx, "UPDATE logins SET revoked = TRUE WHERE subject = $1 AND id <> $2", subject, keep)
	}

	if err == nil {
		err = tx.Commit()
	}

	if err != nil {
		return errors.Join(fmt.Errorf("store: change password: %w", err), tx.Rollback())
	}

	return nil
}

// CreateAccount adds a local account with its user and its first setup link.
//
// Parameters:
//   - ctx: cancellation.
//   - account: the account to add.
//
// Returns:
//   - error: [ErrTaken] when the username or subject is in use, or a failed
//     statement.
func (s *Store) CreateAccount(ctx context.Context, account *NewAccount) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}

	err = s.createAccountIn(ctx, tx, account)
	if err == nil {
		err = tx.Commit()
	}

	if err != nil {
		return errors.Join(fmt.Errorf("store: create account: %w", err), tx.Rollback())
	}

	return nil
}

// ImportAccount keeps a local account from the configuration file in the
// store. Its user keeps their subject. Their role becomes the role set in
// gpsu unless one is set already. A username the store already has is left
// as it is.
//
// Parameters:
//   - ctx: cancellation.
//   - account: the account with its password hash.
//   - role: the role the file gives it.
//
// Returns:
//   - bool: true when the account was added.
//   - error: a failed statement.
func (s *Store) ImportAccount(ctx context.Context, account *Account, role string) (bool, error) {
	added := false

	err := s.inTx(ctx, "import account", func(tx *sql.Tx) error {
		err := s.lock(ctx, tx, usersLockKey)
		if err != nil {
			return err
		}

		var taken bool

		err = tx.QueryRowContext(ctx, s.dialect.rebind(`SELECT EXISTS (SELECT 1 FROM local_accounts
			WHERE username = $1 OR subject = $2)`), account.Username, account.Subject).Scan(&taken)
		if err != nil {
			return fmt.Errorf("check username: %w", err)
		}

		if taken {
			return nil
		}

		createdMs := account.Created.UnixMilli()

		err = s.exec(ctx, tx, `INSERT INTO users (`+userColumns+`) VALUES ($1, $2, '', '', $3, FALSE, 0, $4, $4)
			ON CONFLICT (subject) DO UPDATE SET role_override = CASE WHEN users.role_override = ''
			THEN excluded.role_override ELSE users.role_override END`,
			account.Subject, account.Username, role, createdMs)
		if err != nil {
			return err
		}

		err = s.exec(ctx, tx, `INSERT INTO local_accounts (`+accountColumns+`) VALUES ($1, $2, $3, $4, $5, $5)`,
			account.Subject, account.Username, account.CreatedBy, account.PasswordHash, createdMs)
		if err != nil {
			return err
		}

		added = true

		return nil
	})
	if err != nil {
		return false, err
	}

	return added, nil
}

// SaveSetupLink stores a local account's setup link. It replaces the
// account's earlier link, which then stops working.
//
// Parameters:
//   - ctx: cancellation.
//   - link: the link.
//
// Returns:
//   - error: [ErrNotFound] for a user without a local account, or a failed
//     statement.
func (s *Store) SaveSetupLink(ctx context.Context, link *SetupLink) error {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind(`INSERT INTO setup_links
		(subject, secret_hash, created_ms, expires_ms)
		SELECT $1, $2, $3, $4 WHERE EXISTS (SELECT 1 FROM local_accounts WHERE subject = $1)
		ON CONFLICT (subject) DO UPDATE SET secret_hash = excluded.secret_hash,
			created_ms = excluded.created_ms, expires_ms = excluded.expires_ms`),
		link.Subject, link.SecretHash, link.Created.UnixMilli(), link.Expires.UnixMilli())
	if err == nil {
		err = requireRow(result)
	}

	if err != nil {
		return fmt.Errorf("store: save setup link: %w", err)
	}

	return nil
}

// SetupLink returns the setup link with a secret's hash, while it still
// works.
//
// Parameters:
//   - ctx: cancellation.
//   - secretHash: the SHA-256 of the link's secret.
//   - now: the current time.
//
// Returns:
//   - SetupLink: the link.
//   - bool: false for a link that does not exist or has expired.
//   - error: a failed query.
func (s *Store) SetupLink(ctx context.Context, secretHash []byte, now time.Time) (SetupLink, bool, error) {
	var (
		link                 SetupLink
		createdMS, expiresMS int64
	)

	err := s.db.QueryRowContext(ctx, s.dialect.rebind(`SELECT subject, secret_hash, created_ms, expires_ms
		FROM setup_links WHERE secret_hash = $1 AND expires_ms > $2`), secretHash, now.UnixMilli()).
		Scan(&link.Subject, &link.SecretHash, &createdMS, &expiresMS)
	if errors.Is(err, sql.ErrNoRows) {
		return SetupLink{}, false, nil
	}

	if err != nil {
		return SetupLink{}, false, fmt.Errorf("store: read setup link: %w", err)
	}

	link.Created, link.Expires = time.UnixMilli(createdMS), time.UnixMilli(expiresMS)

	return link, true, nil
}

// UseSetupLink sets a password through a setup link. The link stops
// working. Every login and token of the account's user from before it ends.
//
// Parameters:
//   - ctx: cancellation.
//   - secretHash: the SHA-256 of the link's secret.
//   - passwordHash: the new Argon2id hash.
//   - now: the current time.
//
// Returns:
//   - string: the account's subject.
//   - error: [ErrNotFound] for a link that does not exist or has expired,
//     or a failed statement.
func (s *Store) UseSetupLink(
	ctx context.Context, secretHash []byte, passwordHash string, now time.Time,
) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("store: begin: %w", err)
	}

	subject, err := s.useSetupLinkIn(ctx, tx, secretHash, passwordHash, now)
	if err == nil {
		err = tx.Commit()
	}

	if err != nil {
		return "", errors.Join(fmt.Errorf("store: use setup link: %w", err), tx.Rollback())
	}

	return subject, nil
}

// accountBy returns a local account by one of its unique columns.
//
// Parameters:
//   - ctx: cancellation.
//   - column: "username" or "subject".
//   - value: the column's value.
//
// Returns:
//   - Account: the account.
//   - bool: false when none matches.
//   - error: a failed query.
func (s *Store) accountBy(ctx context.Context, column, value string) (Account, bool, error) {
	account, err := scanAccount(s.db.QueryRowContext(ctx, s.dialect.rebind(
		"SELECT "+accountColumns+" FROM local_accounts WHERE "+column+" = $1",
	), value))
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, false, nil
	}

	if err != nil {
		return Account{}, false, fmt.Errorf("store: read account: %w", err)
	}

	return account, true, nil
}

// createAccountIn adds a local account inside a transaction.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - account: the account to add.
//
// Returns:
//   - error: [ErrTaken], or a failed statement.
func (s *Store) createAccountIn(ctx context.Context, tx *sql.Tx, account *NewAccount) error {
	var taken bool

	err := tx.QueryRowContext(ctx, s.dialect.rebind(`SELECT
		EXISTS (SELECT 1 FROM users WHERE subject = $1) OR
		EXISTS (SELECT 1 FROM local_accounts WHERE username = $2)`),
		account.Account.Subject, account.Account.Username).Scan(&taken)
	if err != nil {
		return fmt.Errorf("check username: %w", err)
	}

	if taken {
		return ErrTaken
	}

	createdMs := account.Account.Created.UnixMilli()

	err = s.exec(ctx, tx, `INSERT INTO users (`+userColumns+`) VALUES ($1, $2, '', '', $3, FALSE, 0, $4, $4)`,
		account.Account.Subject, account.Name, account.Role, createdMs)
	if err != nil {
		return err
	}

	err = s.exec(ctx, tx, `INSERT INTO local_accounts (`+accountColumns+`) VALUES ($1, $2, $3, '', $4, 0)`,
		account.Account.Subject, account.Account.Username, account.Account.CreatedBy, createdMs)
	if err != nil {
		return err
	}

	return s.exec(ctx, tx, `INSERT INTO setup_links (subject, secret_hash, created_ms, expires_ms)
		VALUES ($1, $2, $3, $4)`, account.Account.Subject, account.Link.SecretHash, account.Link.Created.UnixMilli(),
		account.Link.Expires.UnixMilli())
}

// setPassword sets a local account's password hash inside a transaction.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - subject: the user.
//   - passwordHash: the new hash.
//   - now: the current time.
//
// Returns:
//   - error: [ErrNotFound], or a failed statement.
func (s *Store) setPassword(ctx context.Context, tx *sql.Tx, subject, passwordHash string, now time.Time) error {
	result, err := tx.ExecContext(ctx, s.dialect.rebind(
		"UPDATE local_accounts SET password_hash = $2, changed_ms = $3 WHERE subject = $1",
	), subject, passwordHash, now.UnixMilli())
	if err != nil {
		return fmt.Errorf("set password: %w", err)
	}

	return requireRow(result)
}

// useSetupLinkIn sets a password through a setup link inside a transaction.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - secretHash: the SHA-256 of the link's secret.
//   - passwordHash: the new hash.
//   - now: the current time.
//
// Returns:
//   - string: the account's subject.
//   - error: [ErrNotFound], or a failed statement.
func (s *Store) useSetupLinkIn(
	ctx context.Context, tx *sql.Tx, secretHash []byte, passwordHash string, now time.Time,
) (string, error) {
	var subject string

	err := tx.QueryRowContext(ctx, s.dialect.rebind(`DELETE FROM setup_links
		WHERE secret_hash = $1 AND expires_ms > $2 RETURNING subject`), secretHash, now.UnixMilli()).Scan(&subject)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}

	if err != nil {
		return "", fmt.Errorf("use link: %w", err)
	}

	err = s.setPassword(ctx, tx, subject, passwordHash, now)
	if err != nil {
		return "", err
	}

	err = s.exec(ctx, tx, "UPDATE users SET not_before_ms = $2 WHERE subject = $1", subject, now.UnixMilli())
	if err == nil {
		err = s.exec(ctx, tx, "UPDATE logins SET revoked = TRUE WHERE subject = $1", subject)
	}

	return subject, err
}

// scanAccount reads a local account in accountColumns' order.
//
// Parameters:
//   - row: the row.
//
// Returns:
//   - Account: the account.
//   - error: a failed scan.
func scanAccount(row interface{ Scan(dest ...any) error }) (Account, error) {
	var (
		account              Account
		createdMS, changedMS int64
	)

	err := row.Scan(&account.Subject, &account.Username, &account.CreatedBy, &account.PasswordHash, &createdMS,
		&changedMS)
	if err != nil {
		return Account{}, err //nolint:wrapcheck // Callers add the context.
	}

	account.Created, account.Changed = time.UnixMilli(createdMS), timeOrZero(changedMS)

	return account, nil
}
