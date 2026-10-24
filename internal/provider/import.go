// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Import bookkeeping.
const (
	// importedSetting names the setting that records the import. It keeps a
	// provider an admin removes later from coming back from the file.
	importedSetting = "identity-provider-imported"

	// fromFile records who set an imported provider.
	fromFile = "configuration file"

	// actionImported records the provider imported from the file.
	actionImported = "provider-imported"
)

// Import keeps the configuration file's provider in the store. It runs once
// with a store. It records the import even without a provider in the file.
// A provider an admin set first stays. A client secret from Vault stays
// named in Vault. One from a file is encrypted with the seal key.
//
// Parameters:
//   - ctx: cancellation.
//   - api: the configuration file's api block, or nil without one.
//
// Returns:
//   - bool: true when the file's provider was imported.
//   - error: [ErrInvalid] for a secret with nothing to keep it, or a failed
//     query or statement.
func (s *Service) Import(ctx context.Context, api *config.API) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.cfg.Store.Setting(ctx, importedSetting)
	if err == nil {
		return false, nil
	}

	if !errors.Is(err, store.ErrNotFound) {
		return false, wrap(err)
	}

	imported, err := s.importFile(ctx, api)
	if err != nil {
		return false, err
	}

	err = s.cfg.Store.PutSetting(ctx, importedSetting, "true", s.cfg.Now(), fromFile)
	if err != nil {
		return false, wrap(err)
	}

	return imported, nil
}

// importFile stores the file's provider unless the store has one.
//
// Parameters:
//   - ctx: cancellation.
//   - api: the api block, or nil.
//
// Returns:
//   - bool: true when it was stored.
//   - error: [ErrInvalid], or a failed query or statement.
func (s *Service) importFile(ctx context.Context, api *config.API) (bool, error) {
	if api == nil || api.Auth == nil {
		return false, nil
	}

	_, found, err := s.load(ctx)
	if err != nil || found {
		return false, err
	}

	change := Change{
		SecretVault: nil, Secret: api.Auth.Web.Secret, Name: api.ProviderName, Issuer: api.Auth.Web.Issuer,
		ClientID: api.Auth.Web.ID, CLI: make([]Client, 0, len(api.Auth.CLI)),
		Roles: Roles{
			Admins: api.Auth.Roles.Admins, Operators: api.Auth.Roles.Operators, Viewers: api.Auth.Roles.Viewers,
		},
		ConfirmIssuer: false,
	}

	if api.ClientSecretRef != nil {
		change.Secret = ""
		change.SecretVault = &config.VaultSecret{
			Mount: api.ClientSecretRef.Mount, Path: api.ClientSecretRef.Path, Key: api.ClientSecretRef.Key,
		}
	}

	for _, client := range api.Auth.CLI {
		change.CLI = append(change.CLI, Client{Issuer: client.Issuer, ClientID: client.ID})
	}

	doc, err := s.next(&change, nil, false)
	if err != nil {
		return false, fmt.Errorf("api.oidc: %w", err)
	}

	err = s.put(ctx, &doc, fromFile)
	if err != nil {
		return false, err
	}

	s.audit(ctx, fromFile, actionImported, doc.Issuer)

	return true, nil
}
