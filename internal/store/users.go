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

// User is a user as stored.
type User struct {
	// Created is when the user first signed in.
	Created time.Time

	// LastSeen is when the user was last active. It is exact to within a
	// minute.
	LastSeen time.Time

	// NotBefore ends every login and token issued before it, or is zero.
	NotBefore time.Time

	// Subject is the identity provider's identifier of the user.
	Subject string

	// Name is the display name.
	Name string

	// Email is the email address.
	Email string

	// GroupRole is the role the provider's groups gave, or "".
	GroupRole string

	// RoleOverride is the role an admin set in gpsu, or "".
	RoleOverride string

	// Disabled reports a user an admin has blocked.
	Disabled bool
}

// Sighting is what a sign-in or token says about a user.
type Sighting struct {
	// Subject is the identity provider's identifier of the user.
	Subject string

	// Name is the display name.
	Name string

	// Email is the email address.
	Email string

	// GroupRole is the role the provider's groups give, or "".
	GroupRole string
}

// UserChange is an admin's change to a user. A nil field is left as it is.
type UserChange struct {
	// RoleOverride sets the role set in gpsu, or "" to clear it.
	RoleOverride *string

	// Disabled blocks or unblocks the user.
	Disabled *bool
}

// seenEvery is how stale last-seen times may get. The API then does not write
// on every request.
const seenEvery = time.Minute

// userColumns are a user's columns in User's scan order.
const userColumns = `subject, name, email, group_role, role_override, disabled, not_before_ms, created_ms,
	last_seen_ms`

// countAdmins counts the enabled users whose role is admin. A user's role is
// the one set in gpsu when there is one. Otherwise it is the group role.
const countAdmins = `SELECT count(*) FROM users WHERE NOT disabled AND
	(role_override = 'admin' OR (role_override = '' AND group_role = 'admin'))`

// User errors.
var (
	// ErrNotFound reports a user, login, or token that does not exist.
	ErrNotFound = errors.New("store: not found")

	// ErrLastAdmin reports a change that would leave no enabled admin.
	ErrLastAdmin = errors.New("store: the change would leave no enabled admin")
)

// Role returns the user's role. An admin's choice in gpsu wins over the
// role their groups give.
//
// Returns:
//   - string: the role, or "" for none.
func (u *User) Role() string {
	if u.RoleOverride != "" {
		return u.RoleOverride
	}

	return u.GroupRole
}

// ChangeUser applies an admin's change to a user. It refuses a change that
// would leave no enabled admin where there was one.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - change: the change.
//
// Returns:
//   - User: the user after the change.
//   - error: [ErrNotFound], [ErrLastAdmin], [ErrOwner], or a failed statement.
func (s *Store) ChangeUser(ctx context.Context, subject string, change UserChange) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("store: begin: %w", err)
	}

	user, err := s.changeUserIn(ctx, tx, subject, change)
	if err == nil {
		err = tx.Commit()
	}

	if err != nil {
		return User{}, errors.Join(fmt.Errorf("store: change user: %w", err), tx.Rollback())
	}

	return user, nil
}

// SeeUser records a sign-in or token. It creates the user on first sight.
// Otherwise it refreshes their details and last-seen time.
//
// Parameters:
//   - ctx: cancellation.
//   - sighting: what the sign-in or token says.
//   - now: the current time.
//
// Returns:
//   - User: the user.
//   - bool: true when the user was created.
//   - error: a failed statement.
func (s *Store) SeeUser(ctx context.Context, sighting Sighting, now time.Time) (User, bool, error) {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind(`INSERT INTO users
		(subject, name, email, group_role, created_ms, last_seen_ms) VALUES ($1, $2, $3, $4, $5, $5)
		ON CONFLICT DO NOTHING`),
		sighting.Subject, sighting.Name, sighting.Email, sighting.GroupRole, now.UnixMilli())
	if err != nil {
		return User{}, false, fmt.Errorf("store: create user: %w", err)
	}

	inserted, err := result.RowsAffected()
	if err != nil {
		return User{}, false, fmt.Errorf("store: create user: %w", err)
	}

	if inserted == 0 {
		err = s.exec(ctx, s.db, `UPDATE users SET name = $2, email = $3, group_role = $4, last_seen_ms = $5
			WHERE subject = $1 AND (name <> $2 OR email <> $3 OR group_role <> $4 OR last_seen_ms < $6)`,
			sighting.Subject, sighting.Name, sighting.Email, sighting.GroupRole, now.UnixMilli(),
			now.Add(-seenEvery).UnixMilli())
		if err != nil {
			return User{}, false, fmt.Errorf("store: refresh user: %w", err)
		}
	}

	user, found, err := s.User(ctx, sighting.Subject)
	if err == nil && !found {
		err = ErrNotFound
	}

	return user, inserted > 0, err
}

// SignOutProviderUsers ends every login and token issued until now to the
// identity provider's users. Local accounts keep theirs. A changed or
// removed provider then lets nobody in with what the old one proved.
//
// Parameters:
//   - ctx: cancellation.
//   - now: the current time.
//
// Returns:
//   - error: a failed statement.
func (s *Store) SignOutProviderUsers(ctx context.Context, now time.Time) error {
	return s.inTx(ctx, "sign out provider users", func(tx *sql.Tx) error {
		err := s.exec(ctx, tx, "UPDATE users SET not_before_ms = $1 WHERE subject NOT LIKE 'local:%'", now.UnixMilli())
		if err != nil {
			return err
		}

		return s.exec(ctx, tx, "UPDATE logins SET revoked = TRUE WHERE subject NOT LIKE 'local:%'")
	})
}

// SignOutEverywhere ends every login and token of a user issued until now.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - now: the current time.
//
// Returns:
//   - error: [ErrNotFound], or a failed statement.
func (s *Store) SignOutEverywhere(ctx context.Context, subject string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}

	result, err := tx.ExecContext(ctx, s.dialect.rebind(
		"UPDATE users SET not_before_ms = $2 WHERE subject = $1",
	), subject, now.UnixMilli())
	if err == nil {
		err = requireRow(result)
	}

	if err == nil {
		err = s.exec(ctx, tx, "UPDATE logins SET revoked = TRUE WHERE subject = $1", subject)
	}

	if err == nil {
		err = tx.Commit()
	}

	if err != nil {
		return errors.Join(fmt.Errorf("store: sign out everywhere: %w", err), tx.Rollback())
	}

	return nil
}

// User returns a user.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//
// Returns:
//   - User: the user.
//   - bool: false when there is no such user.
//   - error: a failed query.
func (s *Store) User(ctx context.Context, subject string) (User, bool, error) {
	user, err := scanUser(s.db.QueryRowContext(ctx, s.dialect.rebind(
		"SELECT "+userColumns+" FROM users WHERE subject = $1",
	), subject))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, false, nil
	}

	if err != nil {
		return User{}, false, fmt.Errorf("store: read user: %w", err)
	}

	return user, true, nil
}

// Users returns every user sorted by name.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []User: the users.
//   - error: a failed query.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+userColumns+" FROM users ORDER BY name, subject")
	if err != nil {
		return nil, fmt.Errorf("store: query users: %w", err)
	}

	defer rows.Close()

	users := []User{}

	for rows.Next() {
		user, scanErr := scanUser(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: read users: %w", scanErr)
		}

		users = append(users, user)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read users: %w", err)
	}

	return users, nil
}

// changeUserIn applies a change within a transaction holding the users lock.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - subject: the user.
//   - change: the change.
//
// Returns:
//   - User: the user after the change.
//   - error: [ErrNotFound], [ErrLastAdmin], [ErrOwner], or a failed statement.
func (s *Store) changeUserIn(ctx context.Context, tx *sql.Tx, subject string, change UserChange) (User, error) {
	err := s.lock(ctx, tx, usersLockKey)
	if err != nil {
		return User{}, err
	}

	var before int

	err = tx.QueryRowContext(ctx, countAdmins).Scan(&before)
	if err != nil {
		return User{}, fmt.Errorf("count admins: %w", err)
	}

	role, disabled := "", false
	if change.RoleOverride != nil {
		role = *change.RoleOverride
	}

	if change.Disabled != nil {
		disabled = *change.Disabled
	}

	result, err := tx.ExecContext(ctx, s.dialect.rebind(`UPDATE users SET
		role_override = CASE WHEN $2 THEN $3 ELSE role_override END,
		disabled = CASE WHEN $4 THEN $5 ELSE disabled END
		WHERE subject = $1`),
		subject, change.RoleOverride != nil, role, change.Disabled != nil, disabled)
	if err == nil {
		err = requireRow(result)
	}

	if err != nil {
		return User{}, err
	}

	err = s.checkAdminsIn(ctx, tx, subject, before)
	if err != nil {
		return User{}, err
	}

	return scanUser(tx.QueryRowContext(ctx, s.dialect.rebind("SELECT "+userColumns+" FROM users WHERE subject = $1"),
		subject))
}

// checkAdminsIn reports a change that left no enabled admin where there was
// one. It also reports one that left the owner unable to own gpsu.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction that made the change.
//   - subject: the user changed.
//   - before: how many enabled admins there were before the change.
//
// Returns:
//   - error: [ErrLastAdmin], [ErrOwner], or a failed query.
func (s *Store) checkAdminsIn(ctx context.Context, tx *sql.Tx, subject string, before int) error {
	var after int

	err := tx.QueryRowContext(ctx, countAdmins).Scan(&after)
	if err != nil {
		return fmt.Errorf("count admins: %w", err)
	}

	if before > 0 && after == 0 {
		return ErrLastAdmin
	}

	return s.checkOwnerIn(ctx, tx, subject)
}

// requireRow reports a statement that changed no row.
//
// Parameters:
//   - result: the statement's result.
//
// Returns:
//   - error: [ErrNotFound] when no row changed.
func requireRow(result sql.Result) error {
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}

	if changed == 0 {
		return ErrNotFound
	}

	return nil
}

// scanUser reads a user's columns.
//
// Parameters:
//   - row: a row from a query that selects userColumns.
//
// Returns:
//   - User: the user.
//   - error: a failed scan.
func scanUser(row interface{ Scan(dest ...any) error }) (User, error) {
	var (
		user                               User
		notBeforeMS, createdMS, lastSeenMS int64
	)

	err := row.Scan(&user.Subject, &user.Name, &user.Email, &user.GroupRole, &user.RoleOverride, &user.Disabled,
		&notBeforeMS, &createdMS, &lastSeenMS)
	if err != nil {
		return User{}, err //nolint:wrapcheck // Callers add the context.
	}

	if notBeforeMS != 0 {
		user.NotBefore = time.UnixMilli(notBeforeMS)
	}

	user.Created, user.LastSeen = time.UnixMilli(createdMS), time.UnixMilli(lastSeenMS)

	return user, nil
}
