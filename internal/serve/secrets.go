// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// keySecrets counts the secrets read from Vault.
const keySecrets = "secrets"

// openSecrets reads the secrets kept in Vault, when the configuration names
// any. Each BMC password gets a source that reads it again at each login, so
// a rotation in Vault reaches the next login. It is read once now as well, so
// a missing secret stops gpsu before it touches a fan. The PostgreSQL URI
// and the OIDC client secret are read once.
//
// Parameters:
//   - ctx: cancellation for reading.
//   - cfg: the configuration. Its secrets in Vault are filled in.
//
// Returns:
//   - func(): revokes gpsu's Vault token. It does nothing without Vault.
//   - error: a client that cannot be made, or a secret that cannot be read.
func (s *Service) openSecrets(ctx context.Context, cfg *config.Serve) (func(), error) {
	if cfg.Vault == nil {
		return func() {}, nil
	}

	client, err := vault.New(*cfg.Vault)
	if err != nil {
		return nil, fmt.Errorf("vault: %w", err)
	}

	count, err := fillSecrets(ctx, client, cfg)
	if err != nil {
		return nil, err
	}

	s.log.Info(ctx, "Read secrets from Vault", keySecrets, count)

	return func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()

		err := client.Close(closeCtx)
		if err != nil {
			s.log.Warn(ctx, "Revoking the Vault token failed", keyError, err)
		}
	}, nil
}

// fillSecrets reads each secret the configuration keeps in Vault.
//
// Parameters:
//   - ctx: cancellation for reading.
//   - client: the Vault client.
//   - cfg: the configuration. Its secrets in Vault are filled in.
//
// Returns:
//   - int: how many secrets were read.
//   - error: the first secret that cannot be read.
func fillSecrets(ctx context.Context, client *vault.Client, cfg *config.Serve) (int, error) {
	count := 0

	read := func(ref *vault.Ref, setting string) (secret.Secret, error) {
		value, _, err := client.Read(ctx, *ref)
		if err != nil {
			return "", fmt.Errorf("%s: %w", setting, err)
		}

		count++

		return value, nil
	}

	var err error

	if cfg.Store.URIRef != nil {
		cfg.Store.URI, err = read(cfg.Store.URIRef, "store.uri")
		if err != nil {
			return 0, err
		}
	}

	if cfg.API != nil && cfg.API.ClientSecretRef != nil {
		cfg.API.Auth.Web.Secret, err = read(cfg.API.ClientSecretRef, "api.oidc.clientSecret")
		if err != nil {
			return 0, err
		}
	}

	for i := range cfg.Targets {
		target := &cfg.Targets[i]
		if target.PasswordRef == nil {
			continue
		}

		_, err = read(target.PasswordRef, "servers "+target.Control.Name+" password")
		if err != nil {
			return 0, err
		}

		target.Session.Password = client.Secret(*target.PasswordRef)
	}

	return count, nil
}
