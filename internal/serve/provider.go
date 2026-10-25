// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/provider"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// identityProvider imports the configuration file's identity provider the
// first time gpsu starts with this store. It then gives sign-in the stored
// provider. gpsu warns at every start while the file still names one. It
// ignores the file's provider after the import.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the configuration. Its api block is set.
//   - keep: the store.
//   - held: holds the seal keys and the Vault client.
//
// Returns:
//   - *auth.Live: the authenticator sign-in uses.
//   - *provider.Service: keeps the provider.
//   - error: a provider that cannot be imported or read.
func (s *Service) identityProvider(
	ctx context.Context, cfg *config.Serve, keep *store.Store, held *serverState,
) (*auth.Live, *provider.Service, error) {
	live := auth.NewLive()

	var secrets provider.Secrets

	if held.secrets != nil {
		secrets = held.secrets
	}

	providers := provider.New(provider.Config{
		Store: keep, Live: live, Secrets: secrets, Log: s.log, Keys: held.keys, Now: s.now, Check: nil,
		PublicURL: cfg.API.PublicURL.String(),
	})

	imported, err := providers.Import(ctx, cfg.API)
	if err != nil {
		return nil, nil, fmt.Errorf("import the identity provider: %w", err)
	}

	err = providers.Start(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read the identity provider: %w", err)
	}

	if imported {
		s.log.Info(ctx, "Imported the identity provider from the configuration file", keyIssuer, live.Issuer())
	}

	if cfg.API.Auth != nil {
		s.log.Warn(ctx,
			"gpsu ignores api.oidc and api.roles. Manage the identity provider under Settings › Sign-in. "+
				"Then remove the keys")
	}

	return live, providers, nil
}
