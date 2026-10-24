// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/provider"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// Provider keeps the identity provider. [provider.Service] implements it.
type Provider interface {
	// Current returns the provider.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - provider.Settings: the provider. It is not enabled without one.
	//   - error: a failed query.
	Current(ctx context.Context) (provider.Settings, error)

	// Remove removes the provider and signs out its users.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//
	// Returns:
	//   - error: [provider.ErrNotSet], or a failed query or statement.
	Remove(ctx context.Context, actor string) error

	// Save sets or changes the provider.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - change: the new provider.
	//
	// Returns:
	//   - error: [provider.ErrInvalid], [provider.ErrConfirm],
	//     [provider.ErrCheck], or a failed query or statement.
	Save(ctx context.Context, actor string, change *provider.Change) error
}

// ProviderSettings is the identity provider as the API shows it. The client
// secret is never shown.
type ProviderSettings struct {
	// ClientSecretVault names the client secret's key in Vault, or is nil.
	ClientSecretVault *config.VaultSecret `json:"clientSecretVault,omitempty"`

	// Name names the provider on the sign-in page, or is "".
	Name string `json:"name"`

	// Issuer is the web client's issuer URL.
	Issuer string `json:"issuer"`

	// ClientID is the web client's ID.
	ClientID string `json:"clientID"` //nolint:tagliatelle // "ID" is an initialism.

	// ClientSecret says where the secret is kept: "encrypted", "vault", or
	// "" without a provider.
	ClientSecret string `json:"clientSecret"`

	// RedirectURL is the web client's callback. The provider must allow it.
	RedirectURL string `json:"redirectURL"` //nolint:tagliatelle // "URL" is an initialism.

	// CLI are the command-line clients.
	CLI []provider.Client `json:"cli"`

	// Roles map groups to roles.
	Roles provider.Roles `json:"roles"`

	// Enabled reports that a provider is set.
	Enabled bool `json:"enabled"`
}

// ProviderChange is a new identity provider.
type ProviderChange struct {
	// ClientSecretVault names the client secret's key in Vault, or is nil.
	ClientSecretVault *config.VaultSecret `json:"clientSecretVault,omitempty"`

	// ClientSecret is a new client secret, or "" to keep the current one.
	ClientSecret string `json:"clientSecret,omitempty"`

	// Name names the provider on the sign-in page, or is "".
	Name string `json:"name"`

	// Issuer is the web client's issuer URL.
	Issuer string `json:"issuer"`

	// ClientID is the web client's ID.
	ClientID string `json:"clientID"` //nolint:tagliatelle // "ID" is an initialism.

	// CLI are the command-line clients.
	CLI []provider.Client `json:"cli"`

	// Roles map groups to roles.
	Roles provider.Roles `json:"roles"`

	// ConfirmIssuer allows a new issuer. A new issuer signs out every user of
	// the provider.
	ConfirmIssuer bool `json:"confirmIssuer,omitempty"`
}

// Where a client secret is kept, as [ProviderSettings.ClientSecret] says.
const (
	// SecretEncrypted is a secret encrypted with the seal key.
	SecretEncrypted = "encrypted"

	// SecretVault is a secret named in Vault.
	SecretVault = "vault"
)

// registerProvider installs the routes that manage the identity provider for
// admins. A personal API token may use them. An install without a provider
// can then set its first one from the command line.
//
// Parameters:
//   - v1: the group the routes go under.
func (s *API) registerProvider(v1 fiber.Router) {
	if s.deps.Provider == nil {
		return
	}

	admin := authz.RequireRole(auth.RoleAdmin)
	v1.Get("/provider", admin, s.getProvider)
	v1.Put("/provider", admin, s.putProvider)
	v1.Delete("/provider", admin, s.deleteProvider)
}

// deleteProvider removes the identity provider.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 without a provider, or a failed statement.
func (s *API) deleteProvider(c fiber.Ctx) error {
	err := s.deps.Provider.Remove(c.Context(), authz.CallerOf(c).User.Subject)
	if errors.Is(err, provider.ErrNotSet) {
		return fiber.NewError(fiber.StatusNotFound, "no identity provider is set")
	}

	if err != nil {
		return fmt.Errorf("remove the identity provider: %w", err)
	}

	return s.getProvider(c)
}

// getProvider serves the identity provider.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query.
func (s *API) getProvider(c fiber.Ctx) error {
	current, err := s.deps.Provider.Current(c.Context())
	if err != nil {
		return fmt.Errorf("read the identity provider: %w", err)
	}

	return c.JSON(providerSettingsOf(&current))
}

// putProvider sets or changes the identity provider from the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 for a provider that is not valid, a 409 for a new issuer
//     not confirmed, a 422 for an issuer that did not answer, or a failed
//     statement.
func (s *API) putProvider(c fiber.Ctx) error {
	var change ProviderChange

	err := decodeStrict(c.Body(), &change)
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "the body must be an identity provider")
	}

	err = s.deps.Provider.Save(c.Context(), authz.CallerOf(c).User.Subject, &provider.Change{
		SecretVault: change.ClientSecretVault, Secret: secret.Secret(change.ClientSecret), Name: change.Name,
		Issuer: change.Issuer, ClientID: change.ClientID, CLI: change.CLI, Roles: change.Roles,
		ConfirmIssuer: change.ConfirmIssuer,
	})

	switch {
	case errors.Is(err, provider.ErrInvalid):
		return fiber.NewError(fiber.StatusBadRequest, reasonOf(err))
	case errors.Is(err, provider.ErrConfirm):
		return fiber.NewError(fiber.StatusConflict,
			"a new issuer signs out every user of the provider. Confirm it with confirmIssuer")
	case errors.Is(err, provider.ErrCheck):
		return fiber.NewError(fiber.StatusUnprocessableEntity,
			"the issuer didn't answer. Check its URL and that gpsu can reach it")
	case err != nil:
		return fmt.Errorf("save the identity provider: %w", err)
	default:
	}

	return s.getProvider(c)
}

// providerSettingsOf shows a provider in the API's terms.
//
// Parameters:
//   - current: the provider.
//
// Returns:
//   - ProviderSettings: the provider.
func providerSettingsOf(current *provider.Settings) ProviderSettings {
	shown := ProviderSettings{
		ClientSecretVault: current.SecretVault, Name: current.Name, Issuer: current.Issuer,
		ClientID: current.ClientID, ClientSecret: "", RedirectURL: current.RedirectURL, CLI: current.CLI,
		Roles: current.Roles, Enabled: current.Enabled,
	}

	switch {
	case !current.Enabled:
	case current.SecretVault != nil:
		shown.ClientSecret = SecretVault
	default:
		shown.ClientSecret = SecretEncrypted
	}

	if shown.CLI == nil {
		shown.CLI = []provider.Client{}
	}

	return shown
}

// reasonOf returns what an [provider.ErrInvalid] says to fix.
//
// Parameters:
//   - err: the error.
//
// Returns:
//   - string: the reason.
func reasonOf(err error) string {
	return strings.TrimPrefix(err.Error(), provider.ErrInvalid.Error()+": ")
}
