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

// pendingSecret is a secret in Vault that the configuration needs.
type pendingSecret struct {
	// ref is the secret's key in Vault.
	ref *vault.Ref

	// fill puts the value read where the configuration needs it.
	fill func(value secret.Secret)

	// setting names the setting for errors.
	setting string
}

// keySecrets counts the secrets read from Vault.
const keySecrets = "secrets"

// openSecrets reads the secrets kept in Vault when the configuration names
// any. They are read once. The client stays open for the servers' passwords
// in Vault. Each of those is read again at each login. A rotation in Vault
// then reaches the next login.
//
// Parameters:
//   - ctx: cancellation for reading.
//   - cfg: the configuration. Its secrets in Vault are filled in.
//
// Returns:
//   - *vault.Client: the client, or nil without Vault.
//   - func(): revokes gpsu's Vault token. It does nothing without Vault.
//   - error: a client that cannot be made, or a secret that cannot be read.
func (s *Service) openSecrets(ctx context.Context, cfg *config.Serve) (*vault.Client, func(), error) {
	if cfg.Vault == nil {
		return nil, func() {}, nil //nolint:nilnil // No vault block is configured, and that is not a failure.
	}

	client, err := vault.New(*cfg.Vault)
	if err != nil {
		return nil, nil, fmt.Errorf("vault: %w", err)
	}

	count, err := fillSecrets(ctx, client, cfg)
	if err != nil {
		return nil, nil, err
	}

	s.log.Info(ctx, "Read secrets from Vault", keySecrets, count)

	return client, func() {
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
	pending := secretsIn(cfg)

	for _, one := range pending {
		value, _, err := client.Read(ctx, *one.ref)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", one.setting, err)
		}

		one.fill(value)
	}

	return len(pending), nil
}

// secretsIn lists the secrets a configuration keeps in Vault.
//
// Parameters:
//   - cfg: the configuration.
//
// Returns:
//   - []pendingSecret: the secrets.
func secretsIn(cfg *config.Serve) []pendingSecret {
	var pending []pendingSecret

	if cfg.Store.URIRef != nil {
		pending = append(pending, pendingSecret{
			ref: cfg.Store.URIRef, setting: "store.uriVault", fill: func(value secret.Secret) { cfg.Store.URI = value },
		})
	}

	if cfg.API != nil && cfg.API.ClientSecretRef != nil {
		pending = append(pending, pendingSecret{
			ref: cfg.API.ClientSecretRef, setting: "api.oidc.clientSecretVault",
			fill: func(value secret.Secret) { cfg.API.Auth.Web.Secret = value },
		})
	}

	if cfg.API != nil && cfg.API.Local != nil {
		for i := range cfg.API.Local.Users {
			user := &cfg.API.Local.Users[i]
			if user.HashRef != nil {
				pending = append(pending, pendingSecret{
					ref: user.HashRef, setting: "api.local.users " + user.Username + " passwordHashVault",
					fill: func(value secret.Secret) { user.Hash = value },
				})
			}
		}
	}

	pending = append(pending, notificationSecrets(cfg.Notifications)...)
	pending = append(pending, sealSecrets(cfg.Seal)...)

	return pending
}

// notificationSecrets lists the notification secrets kept in Vault. They are
// the keys that seal targets set in the web UI and the targets' URLs.
//
// Parameters:
//   - notifications: the notification settings, or nil for none.
//
// Returns:
//   - []pendingSecret: the secrets.
func notificationSecrets(notifications *config.Notifications) []pendingSecret {
	if notifications == nil {
		return nil
	}

	var pending []pendingSecret

	for i := range notifications.Targets {
		notification := &notifications.Targets[i]
		if notification.URLRef != nil {
			pending = append(pending, pendingSecret{
				ref: notification.URLRef, setting: "notifications " + notification.Target.Name + " urlVault",
				fill: func(value secret.Secret) { notification.Target.URL = value },
			})
		}
	}

	return pending
}

// sealSecrets lists the seal keys in Vault.
//
// Parameters:
//   - keys: the seal keys.
//
// Returns:
//   - []pendingSecret: the keys to read from Vault.
func sealSecrets(keys []config.Secret) []pendingSecret {
	var pending []pendingSecret

	for i := range keys {
		key := &keys[i]
		if key.Ref != nil {
			pending = append(pending, pendingSecret{
				ref: key.Ref, setting: "seal keyVault", fill: func(value secret.Secret) { key.Value = value },
			})
		}
	}

	return pending
}
