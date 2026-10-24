// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/provider"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// Providers manages the identity provider of a running gpsu. [Service]
// implements it.
type Providers interface {
	// Remove removes the provider.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: where gpsu is and how to sign in.
	//
	// Returns:
	//   - error: a refused or failed request.
	Remove(ctx context.Context, cfg client.Config) error

	// Set sets the provider or changes what the edits name.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: where gpsu is and how to sign in.
	//   - edits: the changes.
	//
	// Returns:
	//   - rest.ProviderSettings: the provider saved.
	//   - error: a secret that cannot be read, or a refused or failed request.
	Set(ctx context.Context, cfg client.Config, edits *Edits) (rest.ProviderSettings, error)

	// Show returns the provider.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: where gpsu is and how to sign in.
	//
	// Returns:
	//   - rest.ProviderSettings: the provider.
	//   - error: a refused or failed request.
	Show(ctx context.Context, cfg client.Config) (rest.ProviderSettings, error)
}

// Secrets reads a client secret typed at a terminal or piped in.
type Secrets interface {
	// ReadAs reads a secret. A terminal's prompt names it.
	//
	// Parameters:
	//   - label: what it asks for.
	//
	// Returns:
	//   - secret.Secret: the secret.
	//   - error: a failed read.
	ReadAs(label string) (secret.Secret, error)
}

// Edits are the changes to the provider. A nil field stays as it is.
type Edits struct {
	// SecretVault names the client secret's key in Vault.
	SecretVault *config.VaultSecret

	// Name names the provider on the sign-in page.
	Name *string

	// Issuer is the web client's issuer URL.
	Issuer *string

	// ClientID is the web client's ID.
	ClientID *string

	// CLI replaces the command-line clients.
	CLI *[]provider.Client

	// Admins replaces the groups of admins.
	Admins *[]string

	// Operators replaces the groups of operators.
	Operators *[]string

	// Viewers replaces the groups of viewers.
	Viewers *[]string

	// NewSecret asks for a new client secret.
	NewSecret bool

	// ConfirmIssuer allows a new issuer. A new issuer signs out every user of
	// the provider.
	ConfirmIssuer bool
}

// Service manages the identity provider over gpsu's API.
type Service struct {
	// http sends the requests, or is nil for the default client.
	http *http.Client

	// secrets reads the client secret.
	secrets Secrets
}

// path is the provider's path under the API.
const path = "/provider"

// errSecretSources reports a new secret and a key in Vault at once.
var errSecretSources = errors.New("give --client-secret or --client-secret-vault, not both")

// Compile-time check that the service is a [Providers].
var _ Providers = (*Service)(nil)

// New returns a service.
//
// Parameters:
//   - httpClient: sends the requests, or is nil for the default client.
//   - secrets: reads the client secret.
//
// Returns:
//   - *Service: the service.
func New(httpClient *http.Client, secrets Secrets) *Service {
	return &Service{http: httpClient, secrets: secrets}
}

// Remove removes the provider.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: where gpsu is and how to sign in.
//
// Returns:
//   - error: a refused or failed request.
func (s *Service) Remove(ctx context.Context, cfg client.Config) error {
	err := client.New(cfg, s.http).Do(ctx, http.MethodDelete, path, nil, nil)
	if err != nil {
		return fmt.Errorf("remove the identity provider: %w", err)
	}

	return nil
}

// Set sets the provider or changes what the edits name. A first provider
// asks for its client secret unless it is in Vault. A later change asks for
// one only with [Edits.NewSecret].
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: where gpsu is and how to sign in.
//   - edits: the changes.
//
// Returns:
//   - rest.ProviderSettings: the provider saved.
//   - error: a secret that cannot be read, or a refused or failed request.
func (s *Service) Set(ctx context.Context, cfg client.Config, edits *Edits) (rest.ProviderSettings, error) {
	if edits.NewSecret && edits.SecretVault != nil {
		return rest.ProviderSettings{}, errSecretSources
	}

	current, err := s.Show(ctx, cfg)
	if err != nil {
		return rest.ProviderSettings{}, err
	}

	change := edits.apply(&current)

	if edits.NewSecret || (!current.Enabled && edits.SecretVault == nil) {
		typed, readErr := s.secrets.ReadAs("Client secret")
		if readErr != nil {
			return rest.ProviderSettings{}, fmt.Errorf("read the client secret: %w", readErr)
		}

		change.ClientSecret = typed.Reveal()
	}

	var saved rest.ProviderSettings

	err = client.New(cfg, s.http).Do(ctx, http.MethodPut, path, change, &saved)
	if err != nil {
		return rest.ProviderSettings{}, fmt.Errorf("save the identity provider: %w", err)
	}

	return saved, nil
}

// Show returns the provider.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: where gpsu is and how to sign in.
//
// Returns:
//   - rest.ProviderSettings: the provider.
//   - error: a refused or failed request.
func (s *Service) Show(ctx context.Context, cfg client.Config) (rest.ProviderSettings, error) {
	var shown rest.ProviderSettings

	err := client.New(cfg, s.http).Do(ctx, http.MethodGet, path, nil, &shown)
	if err != nil {
		return rest.ProviderSettings{}, fmt.Errorf("read the identity provider: %w", err)
	}

	return shown, nil
}

// apply builds the change from the current provider and the edits. The
// current secret stays unless the edits name a key in Vault.
//
// Parameters:
//   - current: the provider now.
//
// Returns:
//   - *rest.ProviderChange: the change.
func (e *Edits) apply(current *rest.ProviderSettings) *rest.ProviderChange {
	change := &rest.ProviderChange{
		ClientSecretVault: e.SecretVault, ClientSecret: "", Name: current.Name, Issuer: current.Issuer,
		ClientID: current.ClientID, CLI: current.CLI, Roles: current.Roles, ConfirmIssuer: e.ConfirmIssuer,
	}

	for _, field := range []struct {
		edit   *string
		target *string
	}{
		{edit: e.Name, target: &change.Name},
		{edit: e.Issuer, target: &change.Issuer},
		{edit: e.ClientID, target: &change.ClientID},
	} {
		if field.edit != nil {
			*field.target = *field.edit
		}
	}

	for _, field := range []struct {
		edit   *[]string
		target *[]string
	}{
		{edit: e.Admins, target: &change.Roles.Admins},
		{edit: e.Operators, target: &change.Roles.Operators},
		{edit: e.Viewers, target: &change.Roles.Viewers},
	} {
		if field.edit != nil {
			*field.target = *field.edit
		}
	}

	if e.CLI != nil {
		change.CLI = *e.CLI
	}

	return change
}
