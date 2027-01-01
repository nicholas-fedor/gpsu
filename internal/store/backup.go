// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// Snapshot is the state a backup keeps. It holds what an admin set up and
// nothing short-lived. Sessions, logins, overrides, due handoffs, readings, and
// the audit log stay out.
type Snapshot struct {
	// Curves are the curve revisions and states, or nil for a backup made
	// before gpsu kept curves.
	Curves *Curves

	// Inventory is every server, or nil for a backup made before gpsu kept
	// servers.
	Inventory *Inventory
	// Users are every user.
	Users []User

	// Accounts are every local account made in the web UI, with its password
	// hash. Setup links stay out.
	Accounts []Account

	// TOTPFactors are every local account's authenticator app with its
	// encrypted secret.
	TOTPFactors []TOTPFactor

	// RecoveryCodes are every unused recovery code's hash.
	RecoveryCodes []RecoveryCode

	// Passkeys are every local account's passkeys with their encrypted
	// credentials.
	Passkeys []Passkey

	// PasskeyHandles are every local account's WebAuthn user handle.
	PasskeyHandles []PasskeyHandle

	// Preferences are each user's preferences.
	Preferences []Preference

	// Settings are every setting.
	Settings []Setting

	// Themes are every theme an admin added or imported.
	Themes []Theme

	// Dashboards are every dashboard.
	Dashboards []Dashboard

	// Tokens are every personal API token.
	Tokens []Token
}

// Preference is one user's stored preferences.
type Preference struct {
	// Updated is when they were saved.
	Updated time.Time

	// Subject is the user.
	Subject string

	// Value is the preferences as JSON.
	Value string
}

// Setting is one stored setting.
type Setting struct {
	// Updated is when it was saved.
	Updated time.Time

	// Name names it.
	Name string

	// Value is its value as JSON.
	Value string

	// UpdatedBy is who saved it.
	UpdatedBy string
}

// Sections pick what a restore replaces.
type Sections struct {
	// Users merges the users and their preferences. Users added since the
	// snapshot stay.
	Users bool

	// Settings replaces every setting and theme.
	Settings bool

	// Dashboards replaces every dashboard whose owner exists.
	Dashboards bool

	// Tokens replaces every API token whose owner exists.
	Tokens bool

	// Curves replaces every curve revision and state. A snapshot without
	// curves leaves them as they are.
	Curves bool

	// Servers replaces every server. A snapshot without servers leaves them
	// as they are.
	Servers bool
}

// ErrBadEntry reports an entry of a snapshot that can't be restored. It clashes
// with another entry, or something it needs is missing. An edited backup can
// hold such an entry.
var ErrBadEntry = errors.New("store: an entry of the backup can't be restored")

// RestorableBy returns what of a snapshot an admin may restore. No restore
// changes who owns gpsu. Only the owner may restore their own account and
// preferences. The same holds for their API tokens. An admin could otherwise
// edit a backup and take over from the owner. The owner's dashboards are
// restored like any other. They give no access.
//
// Parameters:
//   - actor: the admin who restores.
//   - owner: gpsu's owner, or "" for none.
//
// Returns:
//   - Snapshot: a copy that holds only what the admin may restore.
//   - string: the owner when their own part was left out, or "".
func (s *Snapshot) RestorableBy(actor, owner string) (Snapshot, string) {
	restorable := *s

	restorable.Settings = without(s.Settings, ownerSetting, func(setting *Setting) string { return setting.Name })

	if owner == "" || actor == owner {
		return restorable, ""
	}

	restorable.Users = without(s.Users, owner, func(user *User) string { return user.Subject })
	restorable.Accounts = without(s.Accounts, owner, func(account *Account) string { return account.Subject })
	restorable.TOTPFactors = without(s.TOTPFactors, owner, func(factor *TOTPFactor) string { return factor.Subject })
	restorable.RecoveryCodes = without(s.RecoveryCodes, owner, func(code *RecoveryCode) string { return code.Subject })
	restorable.Passkeys = without(s.Passkeys, owner, func(passkey *Passkey) string { return passkey.Subject })
	restorable.PasskeyHandles = without(s.PasskeyHandles, owner,
		func(handle *PasskeyHandle) string { return handle.Subject })
	restorable.Preferences = without(s.Preferences, owner,
		func(preference *Preference) string { return preference.Subject })
	restorable.Tokens = without(s.Tokens, owner, func(token *Token) string { return token.Subject })

	return restorable, owner
}

// checkMerged refuses a snapshot that lists an entry of a user twice. These
// entries are merged with the current ones by their key. The database would
// therefore keep the later entry instead of refusing it. A username that two
// accounts share is refused too. An account that exists keeps its own username.
// The database would therefore ignore the one in the snapshot.
//
// Returns:
//   - error: a refusal with [ErrBadEntry] for each kind with a repeated entry.
func (s *Snapshot) checkMerged() error {
	return errors.Join(
		checkRepeated("user", s.Users, func(user *User) (string, string) { return user.Subject, user.Subject }),
		// An account listed twice repeats both. It is refused once.
		cmp.Or(
			checkRepeated("local account", s.Accounts,
				func(account *Account) (string, string) { return account.Subject, account.Username }),
			checkRepeated("local account", s.Accounts,
				func(account *Account) (string, string) { return account.Username, account.Username }),
		),
		checkRepeated("preferences entry", s.Preferences,
			func(preference *Preference) (string, string) { return preference.Subject, preference.Subject }),
		checkRepeated("authenticator app", s.TOTPFactors,
			func(factor *TOTPFactor) (string, string) { return factor.Subject, factor.Subject }),
		checkRepeated("passkey handle", s.PasskeyHandles,
			func(handle *PasskeyHandle) (string, string) { return handle.Subject, handle.Subject }),
		checkRepeated("passkey", s.Passkeys,
			func(passkey *Passkey) (string, string) { return string(passkey.ID), passkey.Name }),
	)
}

// Snapshot reads a consistent copy of the state a backup keeps.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - Snapshot: the state.
//   - error: a failed query.
func (s *Store) Snapshot(ctx context.Context) (Snapshot, error) {
	snapshot := Snapshot{
		Users: nil, Accounts: nil, TOTPFactors: nil, RecoveryCodes: nil, Passkeys: nil, PasskeyHandles: nil,
		Preferences: nil, Settings: nil, Themes: nil, Dashboards: nil, Tokens: nil, Curves: nil, Inventory: nil,
	}
	reads := []func(context.Context, *sql.Tx, *Snapshot) error{
		readUsers, readAccounts, readPreferences, readSettings, readThemes, readDashboards, readTokens, readCurves,
		readServers,
	}

	// A backup made before an upgrade reads the old schema. Tables a later
	// migration adds are not there yet.
	if s.schema >= secondFactorsSchema {
		reads = append(reads, readSecondFactors)
	}

	if s.schema >= passkeysSchema {
		reads = append(reads, readPasskeys)
	}

	err := s.inTx(ctx, s.dialect.snapshot, "snapshot",
		func(tx *sql.Tx) error {
			for _, read := range reads {
				err := read(ctx, tx, &snapshot)
				if err != nil {
					return err
				}
			}

			return nil
		})
	if err != nil {
		return Snapshot{}, err
	}

	return snapshot, nil
}

// Restore applies sections of a snapshot in one transaction. It leaves out what
// [Snapshot.RestorableBy] keeps from the admin. Nothing changes when any part
// fails. Nothing changes either when the result would leave no enabled admin
// where there was one. Nor does it when the owner restores a state in which
// they may not own gpsu.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin who restores.
//   - snapshot: the state to restore.
//   - sections: what to restore.
//
// Returns:
//   - error: [ErrLastAdmin], [ErrOwner], a refusal with [ErrBadEntry] that names
//     the entry, or a failed statement.
func (s *Store) Restore(ctx context.Context, actor string, snapshot *Snapshot, sections Sections) error {
	return s.inTx(ctx, nil, "restore", func(tx *sql.Tx) error {
		return s.restoreIn(ctx, tx, actor, snapshot, sections)
	})
}

// restoreIn applies sections of a snapshot within a transaction. It holds the
// users lock so no other change counts admins or moves ownership at the same
// time.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - actor: the admin who restores.
//   - snapshot: the state to restore.
//   - sections: what to restore.
//
// Returns:
//   - error: [ErrLastAdmin], [ErrOwner], [ErrBadEntry], or a failed statement.
func (s *Store) restoreIn(
	ctx context.Context, tx *sql.Tx, actor string, snapshot *Snapshot, sections Sections,
) error {
	err := s.lock(ctx, tx, usersLockKey)
	if err != nil {
		return err
	}

	var before, after int

	err = tx.QueryRowContext(ctx, countAdmins).Scan(&before)
	if err != nil {
		return fmt.Errorf("count admins: %w", err)
	}

	owner, err := s.ownerIn(ctx, tx)
	if err != nil {
		return err
	}

	restorable, kept := snapshot.RestorableBy(actor, owner)

	err = s.restoreSections(ctx, tx, &restorable, sections, kept)
	if err != nil {
		return err
	}

	err = tx.QueryRowContext(ctx, countAdmins).Scan(&after)
	if err != nil {
		return fmt.Errorf("count admins: %w", err)
	}

	if before > 0 && after == 0 {
		return ErrLastAdmin
	}

	// Another admin's restore left the owner as they were.
	if owner == "" || kept != "" {
		return nil
	}

	return s.checkOwnerIn(ctx, tx, owner)
}

// restoreRow writes one entry of a snapshot.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - kind: what the entry is, such as "setting".
//   - name: names the entry among its kind. It must hold no secret, because an
//     admin reads it.
//   - query: the statement that writes the entry.
//   - args: the statement's arguments.
//
// Returns:
//   - error: a refusal with [ErrBadEntry] that names the entry, or a failed
//     statement.
func (s *Store) restoreRow(ctx context.Context, tx *sql.Tx, kind, name, query string, args ...any) error {
	err := s.exec(ctx, tx, query, args...)

	switch s.dialect.breachOf(err) {
	case breachDuplicate:
		return clash(kind, name, err)
	case breachOther:
		return refusal.Wrap(ErrBadEntry,
			fmt.Sprintf("the backup's %s %q is incomplete or needs an entry that is missing", kind, name), err)
	default:
		return err
	}
}

// restoreSections applies the chosen sections of a snapshot. A section the
// snapshot does not hold is left as it is.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the state to restore.
//   - sections: what to restore.
//   - kept: the user whose API tokens stay, or "" for none.
//
// Returns:
//   - error: [ErrBadEntry], or a failed statement.
func (s *Store) restoreSections(
	ctx context.Context, tx *sql.Tx, snapshot *Snapshot, sections Sections, kept string,
) error {
	for _, step := range []struct {
		apply func(context.Context, *sql.Tx, *Snapshot) error
		on    bool
	}{
		{s.restoreUsers, sections.Users},
		{s.restoreSettings, sections.Settings},
		{s.restoreDashboards, sections.Dashboards},
		{func(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
			return s.restoreTokens(ctx, tx, snapshot, kept)
		}, sections.Tokens},
		{s.restoreCurves, sections.Curves && snapshot.Curves != nil},
		{s.restoreServers, sections.Servers && snapshot.Inventory != nil},
	} {
		if step.on {
			err := step.apply(ctx, tx, snapshot)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

// restoreCurves replaces every curve revision and state with the
// snapshot's. The revisions keep their IDs. The states then still name them.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: a state to restore that has curves.
//
// Returns:
//   - error: a curve that does not encode, [ErrBadEntry], or a failed statement.
func (s *Store) restoreCurves(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	for _, statement := range []string{"DELETE FROM curve_states", "DELETE FROM curve_revisions"} {
		err := s.exec(ctx, tx, statement)
		if err != nil {
			return err
		}
	}

	for i := range snapshot.Curves.Revisions {
		revision := &snapshot.Curves.Revisions[i]

		points, err := json.Marshal(revision.Curve)
		if err != nil {
			return fmt.Errorf("encode curve: %w", err)
		}

		err = s.restoreRow(ctx, tx, "curve revision", strconv.FormatInt(revision.ID, 10),
			"INSERT INTO curve_revisions ("+revisionColumns+") VALUES ($1, $2, $3, $4, $5, $6)", revision.ID,
			revision.Server, revision.Created.UnixMilli(), revision.Author, revision.Reason, string(points))
		if err != nil {
			return err
		}
	}

	if reset := s.dialect.resetIdentity("curve_revisions"); reset != "" {
		err := s.exec(ctx, tx, reset)
		if err != nil {
			return err
		}
	}

	for i := range snapshot.Curves.States {
		state := &snapshot.Curves.States[i]

		err := s.restoreRow(ctx, tx, "curve state", state.Server, `INSERT INTO curve_states
			(server, revision_id, pinned, learning, updated_ms, updated_by) VALUES ($1, $2, $3, $4, $5, $6)`,
			state.Server, sql.NullInt64{Int64: state.RevisionID, Valid: state.RevisionID != 0}, state.Pinned,
			state.Learning, state.Updated.UnixMilli(), state.UpdatedBy)
		if err != nil {
			return err
		}
	}

	return nil
}

// restoreServers replaces every server with the snapshot's. Each password
// stays sealed under the key it was sealed with.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: a state to restore that has servers.
//
// Returns:
//   - error: [ErrBadEntry], or a failed statement.
func (s *Store) restoreServers(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	err := s.exec(ctx, tx, "DELETE FROM servers")
	if err != nil {
		return err
	}

	for i := range snapshot.Inventory.Servers {
		server := &snapshot.Inventory.Servers[i]

		err = s.restoreRow(ctx, tx, "server", server.Name,
			`INSERT INTO servers (`+serverColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			server.Name, server.Settings, server.KeyID, server.SealedPassword, server.Created.UnixMilli(),
			server.CreatedBy, server.Updated.UnixMilli(), server.UpdatedBy)
		if err != nil {
			return err
		}
	}

	return nil
}

// restoreDashboards replaces every dashboard with the snapshot's whose owner
// exists.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the state to restore.
//
// Returns:
//   - error: [ErrBadEntry], or a failed statement.
func (s *Store) restoreDashboards(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	err := s.exec(ctx, tx, "DELETE FROM dashboards")
	if err != nil {
		return err
	}

	for i := range snapshot.Dashboards {
		dashboard := &snapshot.Dashboards[i]

		err = s.restoreRow(ctx, tx, "dashboard", dashboard.Name, `INSERT INTO dashboards (`+dashboardColumns+`)
			SELECT $1, $2, $3, $4, $5, $6, $7 WHERE EXISTS (SELECT 1 FROM users WHERE subject = $2)`,
			dashboard.ID, dashboard.Owner, dashboard.Name, dashboard.Shared, dashboard.Layout,
			dashboard.Created.UnixMilli(), dashboard.Updated.UnixMilli())
		if err != nil {
			return err
		}
	}

	return nil
}

// restoreSettings replaces every setting and theme with the snapshot's. The
// setting that holds the owner stays.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the state to restore.
//
// Returns:
//   - error: [ErrBadEntry], or a failed statement.
func (s *Store) restoreSettings(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	err := s.exec(ctx, tx, "DELETE FROM settings WHERE name <> $1", ownerSetting)
	if err != nil {
		return err
	}

	err = s.exec(ctx, tx, "DELETE FROM themes")
	if err != nil {
		return err
	}

	for _, setting := range snapshot.Settings {
		err = s.restoreRow(ctx, tx, "setting", setting.Name,
			"INSERT INTO settings (name, value, updated_ms, updated_by) VALUES ($1, $2, $3, $4)",
			setting.Name, setting.Value, setting.Updated.UnixMilli(), setting.UpdatedBy)
		if err != nil {
			return err
		}
	}

	for _, theme := range snapshot.Themes {
		err = s.restoreRow(ctx, tx, "theme", theme.Name,
			`INSERT INTO themes (`+themeColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			theme.ID, theme.Name, theme.Source, theme.Document, theme.Created.UnixMilli(), theme.CreatedBy,
			theme.Updated.UnixMilli(), theme.UpdatedBy)
		if err != nil {
			return err
		}
	}

	return nil
}

// restoreTokens replaces every API token with the snapshot's whose owner
// exists.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the state to restore.
//   - kept: the user whose tokens stay, or "" for none.
//
// Returns:
//   - error: [ErrBadEntry], or a failed statement.
func (s *Store) restoreTokens(ctx context.Context, tx *sql.Tx, snapshot *Snapshot, kept string) error {
	err := s.exec(ctx, tx, "DELETE FROM api_tokens WHERE subject <> $1", kept)
	if err != nil {
		return err
	}

	for i := range snapshot.Tokens {
		token := &snapshot.Tokens[i]

		err = s.restoreRow(ctx, tx, "API token", token.Name, `INSERT INTO api_tokens
			(id, subject, name, secret_hash, created_ms, expires_ms, last_used_ms)
			SELECT $1, $2, $3, $4, $5, $6, $7 WHERE EXISTS (SELECT 1 FROM users WHERE subject = $2)`,
			token.ID, token.Subject, token.Name, token.SecretHash, token.Created.UnixMilli(),
			token.Expires.UnixMilli(), unixMilliOrZero(token.LastUsed))
		if err != nil {
			return err
		}
	}

	return nil
}

// restoreUsers merges the snapshot's users with their local accounts and
// preferences. A user in the snapshot gets its stored role and state back. Its
// password and preferences come back too. A user added since stays. Logins and
// tokens ended since the snapshot stay ended.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the state to restore.
//
// Returns:
//   - error: [ErrBadEntry], or a failed statement.
func (s *Store) restoreUsers(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	err := snapshot.checkMerged()
	if err != nil {
		return err
	}

	for i := range snapshot.Users {
		user := &snapshot.Users[i]

		err = s.restoreRow(ctx, tx, "user", user.Subject, `INSERT INTO users (`+userColumns+`)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (subject) DO UPDATE SET name = excluded.name, email = excluded.email,
				group_role = excluded.group_role, role_override = excluded.role_override,
				disabled = excluded.disabled, not_before_ms = CASE
					WHEN users.not_before_ms > excluded.not_before_ms THEN users.not_before_ms
					ELSE excluded.not_before_ms END`,
			user.Subject, user.Name, user.Email, user.GroupRole, user.RoleOverride, user.Disabled,
			unixMilliOrZero(user.NotBefore), user.Created.UnixMilli(), user.LastSeen.UnixMilli())
		if err != nil {
			return err
		}
	}

	for i := range snapshot.Accounts {
		account := &snapshot.Accounts[i]

		err = s.restoreRow(ctx, tx, "local account", account.Username,
			`INSERT INTO local_accounts (`+accountColumns+`)
			SELECT $1, $2, $3, $4, $5, $6 WHERE EXISTS (SELECT 1 FROM users WHERE subject = $1)
			ON CONFLICT (subject) DO UPDATE SET password_hash = excluded.password_hash,
				changed_ms = excluded.changed_ms`,
			account.Subject, account.Username, account.CreatedBy, account.PasswordHash, account.Created.UnixMilli(),
			unixMilliOrZero(account.Changed))
		if err != nil {
			return err
		}
	}

	err = s.restoreSecondFactors(ctx, tx, snapshot)
	if err != nil {
		return err
	}

	err = s.restorePasskeys(ctx, tx, snapshot)
	if err != nil {
		return err
	}

	for _, preference := range snapshot.Preferences {
		err = s.restoreRow(ctx, tx, "preferences entry", preference.Subject,
			`INSERT INTO preferences (subject, value, updated_ms)
			SELECT $1, $2, $3 WHERE EXISTS (SELECT 1 FROM users WHERE subject = $1)
			ON CONFLICT (subject) DO UPDATE SET value = excluded.value, updated_ms = excluded.updated_ms`,
			preference.Subject, preference.Value, preference.Updated.UnixMilli())
		if err != nil {
			return err
		}
	}

	return nil
}

// readAccounts reads every local account into a snapshot.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the snapshot.
//
// Returns:
//   - error: a failed query.
func readAccounts(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	return readRows(ctx, tx, "SELECT "+accountColumns+" FROM local_accounts ORDER BY subject",
		func(row *sql.Rows) error {
			account, err := scanAccount(row)
			if err != nil {
				return fmt.Errorf("account: %w", err)
			}

			snapshot.Accounts = append(snapshot.Accounts, account)

			return nil
		})
}

// restoreSecondFactors puts back each account's authenticator app and its
// recovery codes. An account in the backup gets the backup's recovery codes
// in place of its own. An account the store lacks gets none.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the state to restore.
//
// Returns:
//   - error: [ErrBadEntry], or a failed statement.
func (s *Store) restoreSecondFactors(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	for i := range snapshot.TOTPFactors {
		factor := &snapshot.TOTPFactors[i]

		err := s.restoreRow(ctx, tx, "authenticator app", factor.Subject,
			`INSERT INTO totp_factors (`+totpColumns+`)
			SELECT $1, $2, $3, $4, $5, $6, $7 WHERE EXISTS (SELECT 1 FROM local_accounts WHERE subject = $1)
			ON CONFLICT (subject) DO UPDATE SET key_id = excluded.key_id, sealed_secret = excluded.sealed_secret,
				last_step = excluded.last_step, created_ms = excluded.created_ms,
				confirmed_ms = excluded.confirmed_ms, last_used_ms = excluded.last_used_ms`,
			factor.Subject, factor.KeyID, factor.SealedSecret,
			int64(factor.LastStep), //nolint:gosec // A TOTP step fits in an int64.
			factor.Created.UnixMilli(), unixMilliOrZero(factor.Confirmed), unixMilliOrZero(factor.LastUsed))
		if err != nil {
			return err
		}
	}

	replaced := map[string]bool{}

	for _, code := range snapshot.RecoveryCodes {
		if !replaced[code.Subject] {
			err := s.exec(ctx, tx, "DELETE FROM recovery_codes WHERE subject = $1", code.Subject)
			if err != nil {
				return err
			}

			replaced[code.Subject] = true
		}

		err := s.restoreRow(ctx, tx, "recovery code", code.Subject,
			`INSERT INTO recovery_codes (subject, code_hash, created_ms)
			SELECT $1, $2, $3 WHERE EXISTS (SELECT 1 FROM local_accounts WHERE subject = $1)`,
			code.Subject, code.Hash, code.Created.UnixMilli())
		if err != nil {
			return err
		}
	}

	return nil
}

// restorePasskeys puts back each account's WebAuthn user handle and
// passkeys. An account the store lacks gets none.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the state to restore.
//
// Returns:
//   - error: [ErrBadEntry], or a failed statement.
func (s *Store) restorePasskeys(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	for _, handle := range snapshot.PasskeyHandles {
		err := s.restoreRow(ctx, tx, "passkey handle", handle.Subject,
			`INSERT INTO passkey_handles (subject, handle)
			SELECT $1, $2 WHERE EXISTS (SELECT 1 FROM local_accounts WHERE subject = $1)
			ON CONFLICT (subject) DO UPDATE SET handle = excluded.handle`, handle.Subject, handle.Handle)
		if err != nil {
			return err
		}
	}

	for i := range snapshot.Passkeys {
		passkey := &snapshot.Passkeys[i]

		err := s.restoreRow(ctx, tx, "passkey", passkey.Name, `INSERT INTO passkeys (`+passkeyColumns+`)
			SELECT $1, $2, $3, $4, $5, $6, $7 WHERE EXISTS (SELECT 1 FROM local_accounts WHERE subject = $2)
			ON CONFLICT (id) DO UPDATE SET name = excluded.name, key_id = excluded.key_id,
				sealed_credential = excluded.sealed_credential, created_ms = excluded.created_ms,
				last_used_ms = excluded.last_used_ms WHERE passkeys.subject = excluded.subject`,
			passkey.ID, passkey.Subject, passkey.Name, passkey.KeyID, passkey.SealedCredential,
			passkey.Created.UnixMilli(), unixMilliOrZero(passkey.LastUsed))
		if err != nil {
			return err
		}
	}

	return nil
}

// readPasskeys reads every WebAuthn user handle and passkey into a
// snapshot.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the snapshot.
//
// Returns:
//   - error: a failed query.
func readPasskeys(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	err := readRows(ctx, tx, "SELECT subject, handle FROM passkey_handles ORDER BY subject", func(row *sql.Rows) error {
		var handle PasskeyHandle

		err := row.Scan(&handle.Subject, &handle.Handle)
		if err != nil {
			return fmt.Errorf("passkey handle: %w", err)
		}

		snapshot.PasskeyHandles = append(snapshot.PasskeyHandles, handle)

		return nil
	})
	if err != nil {
		return err
	}

	return readRows(ctx, tx, "SELECT "+passkeyColumns+" FROM passkeys ORDER BY subject, created_ms, id",
		func(row *sql.Rows) error {
			passkey, err := scanPasskey(row)
			if err != nil {
				return fmt.Errorf("passkey: %w", err)
			}

			snapshot.Passkeys = append(snapshot.Passkeys, passkey)

			return nil
		})
}

// readSecondFactors reads every authenticator app and recovery code into a
// snapshot.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the snapshot.
//
// Returns:
//   - error: a failed query.
func readSecondFactors(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	err := readRows(ctx, tx, "SELECT "+totpColumns+" FROM totp_factors ORDER BY subject", func(row *sql.Rows) error {
		factor, err := scanTOTP(row)
		if err != nil {
			return fmt.Errorf("totp: %w", err)
		}

		snapshot.TOTPFactors = append(snapshot.TOTPFactors, factor)

		return nil
	})
	if err != nil {
		return err
	}

	return readRows(ctx, tx, "SELECT subject, code_hash, created_ms FROM recovery_codes ORDER BY subject, code_hash",
		func(row *sql.Rows) error {
			var (
				code      RecoveryCode
				createdMS int64
			)

			err := row.Scan(&code.Subject, &code.Hash, &createdMS)
			if err != nil {
				return fmt.Errorf("recovery code: %w", err)
			}

			code.Created = time.UnixMilli(createdMS)
			snapshot.RecoveryCodes = append(snapshot.RecoveryCodes, code)

			return nil
		})
}

// readCurves reads every curve revision and state.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: where they go.
//
// Returns:
//   - error: a failed query, or a stored curve that does not decode.
func readCurves(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	curves := &Curves{Revisions: []Revision{}, States: []CurveState{}}

	err := readRows(ctx, tx, "SELECT "+revisionColumns+" FROM curve_revisions ORDER BY id", func(row *sql.Rows) error {
		revision, scanned := scanRevision(row)

		curves.Revisions = append(curves.Revisions, revision)

		return scanned
	})
	if err != nil {
		return err
	}

	err = readRows(ctx, tx, `SELECT server, revision_id, pinned, learning, updated_ms, updated_by FROM curve_states
		ORDER BY server`, func(row *sql.Rows) error {
		state, scanned := scanCurveState(row)

		curves.States = append(curves.States, state)

		return scanned
	})
	if err != nil {
		return err
	}

	snapshot.Curves = curves

	return nil
}

// scanCurveState reads one curve state from a row.
//
// Parameters:
//   - row: a row of server, revision_id, pinned, learning, updated_ms, and
//     updated_by.
//
// Returns:
//   - CurveState: the state.
//   - error: a failed read.
func scanCurveState(row *sql.Rows) (CurveState, error) {
	var (
		state     CurveState
		revision  sql.NullInt64
		updatedMS int64
	)

	err := row.Scan(&state.Server, &revision, &state.Pinned, &state.Learning, &updatedMS, &state.UpdatedBy)
	if err != nil {
		return CurveState{}, fmt.Errorf("curve state: %w", err)
	}

	state.RevisionID, state.Updated = revision.Int64, time.UnixMilli(updatedMS)

	return state, nil
}

// readDashboards reads every dashboard into a snapshot.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the snapshot.
//
// Returns:
//   - error: a failed query.
func readDashboards(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	return readRows(ctx, tx, "SELECT "+dashboardColumns+" FROM dashboards ORDER BY id", func(row *sql.Rows) error {
		var (
			dashboard            Dashboard
			createdMS, updatedMS int64
		)

		err := row.Scan(&dashboard.ID, &dashboard.Owner, &dashboard.Name, &dashboard.Shared, &dashboard.Layout,
			&createdMS, &updatedMS)
		if err != nil {
			return fmt.Errorf("dashboard: %w", err)
		}

		dashboard.Created, dashboard.Updated = time.UnixMilli(createdMS), time.UnixMilli(updatedMS)
		snapshot.Dashboards = append(snapshot.Dashboards, dashboard)

		return nil
	})
}

// readPreferences reads every user's preferences into a snapshot.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the snapshot.
//
// Returns:
//   - error: a failed query.
func readPreferences(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	return readRows(ctx, tx, "SELECT subject, value, updated_ms FROM preferences ORDER BY subject",
		func(row *sql.Rows) error {
			var (
				preference Preference
				updatedMS  int64
			)

			err := row.Scan(&preference.Subject, &preference.Value, &updatedMS)
			if err != nil {
				return fmt.Errorf("preferences: %w", err)
			}

			preference.Updated = time.UnixMilli(updatedMS)
			snapshot.Preferences = append(snapshot.Preferences, preference)

			return nil
		})
}

// readRows runs a query and reads each of its rows.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the database or a transaction.
//   - query: the query, already in the dialect's placeholders.
//   - read: reads one row.
//   - args: the query's arguments.
//
// Returns:
//   - error: a failed query or read.
func readRows(ctx context.Context, tx interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}, query string, read func(*sql.Rows) error, args ...any,
) error {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("query: %w", err)
	}

	defer rows.Close()

	for rows.Next() {
		err = read(rows)
		if err != nil {
			return fmt.Errorf("read: %w", err)
		}
	}

	return errors.Join(rows.Err(), rows.Close())
}

// readServers reads every server into a snapshot.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the snapshot.
//
// Returns:
//   - error: a failed query.
func readServers(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	inventory := &Inventory{Servers: []Server{}}

	err := readRows(ctx, tx, "SELECT "+serverColumns+" FROM servers ORDER BY name", func(row *sql.Rows) error {
		server, scanned := scanServer(row)

		inventory.Servers = append(inventory.Servers, server)

		return scanned
	})
	if err != nil {
		return err
	}

	snapshot.Inventory = inventory

	return nil
}

// readSettings reads every setting into a snapshot.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the snapshot.
//
// Returns:
//   - error: a failed query.
func readSettings(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	return readRows(ctx, tx, "SELECT name, value, updated_ms, updated_by FROM settings ORDER BY name",
		func(row *sql.Rows) error {
			var (
				setting   Setting
				updatedMS int64
			)

			err := row.Scan(&setting.Name, &setting.Value, &updatedMS, &setting.UpdatedBy)
			if err != nil {
				return fmt.Errorf("setting: %w", err)
			}

			setting.Updated = time.UnixMilli(updatedMS)
			snapshot.Settings = append(snapshot.Settings, setting)

			return nil
		})
}

// readThemes reads every theme into a snapshot.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the snapshot.
//
// Returns:
//   - error: a failed query.
func readThemes(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	return readRows(ctx, tx, "SELECT "+themeColumns+" FROM themes ORDER BY id", func(row *sql.Rows) error {
		theme, err := scanTheme(row)
		if err != nil {
			return fmt.Errorf("theme: %w", err)
		}

		snapshot.Themes = append(snapshot.Themes, theme)

		return nil
	})
}

// readTokens reads every API token into a snapshot.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the snapshot.
//
// Returns:
//   - error: a failed query.
func readTokens(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	return readRows(ctx, tx, `SELECT id, subject, name, secret_hash, created_ms, expires_ms, last_used_ms
		FROM api_tokens ORDER BY id`, func(row *sql.Rows) error {
		var (
			token                            Token
			createdMS, expiresMS, lastUsedMS int64
		)

		err := row.Scan(&token.ID, &token.Subject, &token.Name, &token.SecretHash, &createdMS, &expiresMS,
			&lastUsedMS)
		if err != nil {
			return fmt.Errorf("token: %w", err)
		}

		token.Created, token.Expires, token.LastUsed = time.UnixMilli(createdMS), time.UnixMilli(expiresMS),
			timeOrZero(lastUsedMS)
		snapshot.Tokens = append(snapshot.Tokens, token)

		return nil
	})
}

// readUsers reads every user into a snapshot.
//
// Parameters:
//   - ctx: cancellation.
//   - tx: the transaction.
//   - snapshot: the snapshot.
//
// Returns:
//   - error: a failed query.
func readUsers(ctx context.Context, tx *sql.Tx, snapshot *Snapshot) error {
	return readRows(ctx, tx, "SELECT "+userColumns+" FROM users ORDER BY subject", func(row *sql.Rows) error {
		user, err := scanUser(row)
		if err != nil {
			return fmt.Errorf("user: %w", err)
		}

		snapshot.Users = append(snapshot.Users, user)

		return nil
	})
}

// timeOrZero converts stored milliseconds to a time. It reads 0 as the zero
// time.
//
// Parameters:
//   - ms: the milliseconds since the Unix epoch, or 0.
//
// Returns:
//   - [time.Time]: the time.
func timeOrZero(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}

	return time.UnixMilli(ms)
}

// unixMilliOrZero converts a time to stored milliseconds. It stores the zero
// time as 0.
//
// Parameters:
//   - at: the time.
//
// Returns:
//   - int64: the milliseconds since the Unix epoch, or 0.
func unixMilliOrZero(at time.Time) int64 {
	if at.IsZero() {
		return 0
	}

	return at.UnixMilli()
}

// checkRepeated refuses a list that holds an entry twice.
//
// Parameters:
//   - kind: what an entry is, such as "user".
//   - entries: the list.
//   - identify: returns an entry's key and the name an admin knows it by.
//
// Returns:
//   - error: a refusal with [ErrBadEntry] that names the first repeated entry.
func checkRepeated[T any](kind string, entries []T, identify func(*T) (key, name string)) error {
	seen := make(map[string]bool, len(entries))

	for i := range entries {
		key, name := identify(&entries[i])
		if seen[key] {
			return clash(kind, name, nil)
		}

		seen[key] = true
	}

	return nil
}

// clash refuses a snapshot because one entry clashes with another of its kind.
//
// Parameters:
//   - kind: what the entry is, such as "setting".
//   - name: names the entry among its kind.
//   - detail: the failed statement, or nil for none.
//
// Returns:
//   - error: the refusal with [ErrBadEntry].
func clash(kind, name string, detail error) error {
	return refusal.Wrap(ErrBadEntry,
		fmt.Sprintf("the backup's %[1]s %[2]q clashes with another %[1]s", kind, name), detail)
}

// without returns the items whose key differs from one. It doesn't change the
// slice it is given.
//
// Parameters:
//   - items: the items.
//   - key: the key to leave out.
//   - keyOf: returns an item's key.
//
// Returns:
//   - []T: the rest in order.
func without[T any](items []T, key string, keyOf func(*T) string) []T {
	kept := make([]T, 0, len(items))

	for i := range items {
		if keyOf(&items[i]) != key {
			kept = append(kept, items[i])
		}
	}

	return kept
}
