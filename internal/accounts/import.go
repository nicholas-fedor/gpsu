// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package accounts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// FileAccount is a local account from the configuration file.
type FileAccount struct {
	// Username names the account. It is lowercase.
	Username string

	// Role is the role the file gives it.
	Role auth.Role

	// Hash is the account's password hash.
	Hash password.Hash
}

// Importer keeps the configuration file's accounts in the store.
// [store.Store] implements it.
type Importer interface {
	// Setting returns the JSON document stored under a setting's name.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the setting's name.
	//
	// Returns:
	//   - string: the document.
	//   - error: [store.ErrNotFound] when it was never stored, or a failed
	//     query.
	Setting(ctx context.Context, name string) (string, error)

	// PutSetting stores a setting's JSON document.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the setting's name.
	//   - value: the document.
	//   - at: when it changed.
	//   - by: who changed it.
	//
	// Returns:
	//   - error: a failed statement.
	PutSetting(ctx context.Context, name, value string, at time.Time, by string) error

	// ImportAccount keeps a local account from the configuration file. A
	// username the store already has is left as it is.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - account: the account with its password hash.
	//   - role: the role the file gives it.
	//
	// Returns:
	//   - bool: true when the account was added.
	//   - error: a failed statement.
	ImportAccount(ctx context.Context, account *store.Account, role string) (bool, error)
}

// Import bookkeeping.
const (
	// importedSetting names the setting that records the import. It keeps an
	// account an admin changes later from coming back as the file has it.
	importedSetting = "accounts-imported"

	// fromFile records who made an imported account.
	fromFile = "configuration file"
)

// Import keeps the configuration file's accounts in the store. It runs once.
// Each account keeps its subject. Its user therefore keeps their logins,
// tokens, and preferences. The role the file gives becomes the role set in
// gpsu unless an admin set one already. Later starts leave the store as it
// is.
//
// Parameters:
//   - ctx: cancellation.
//   - keep: the store.
//   - file: the configuration file's accounts.
//   - now: the time of the import.
//
// Returns:
//   - []string: the usernames added. It is empty when the import ran
//     before.
//   - error: [ErrUsername] for an invalid username, or a failed query or
//     statement.
func Import(ctx context.Context, keep Importer, file []FileAccount, now time.Time) ([]string, error) {
	_, err := keep.Setting(ctx, importedSetting)
	if err == nil {
		return nil, nil
	}

	if !errors.Is(err, store.ErrNotFound) {
		return nil, wrap(err)
	}

	var added []string

	for _, account := range file {
		err = CheckUsername(account.Username)
		if err != nil {
			return nil, err
		}

		subject := Subject(account.Username)

		imported, importErr := keep.ImportAccount(ctx, &store.Account{
			Created: now, Changed: now, Subject: subject, Username: account.Username, CreatedBy: fromFile,
			PasswordHash: account.Hash.String(),
		}, string(account.Role))
		if importErr != nil {
			return nil, fmt.Errorf("accounts: import %s: %w", account.Username, importErr)
		}

		if imported {
			added = append(added, account.Username)
		}
	}

	err = keep.PutSetting(ctx, importedSetting, "true", now, fromFile)
	if err != nil {
		return nil, wrap(err)
	}

	return added, nil
}
