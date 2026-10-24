// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package provider

import (
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// Client is an OpenID Connect client the command line signs in through.
type Client struct {
	// Issuer is the client's issuer URL exactly as the provider states it.
	Issuer string `json:"issuer"`

	// ClientID is the client's ID.
	ClientID string `json:"clientID"` //nolint:tagliatelle // "ID" is an initialism.
}

// Roles map the provider's groups to the role a user starts with.
type Roles struct {
	// Admins are the groups whose members administer gpsu.
	Admins []string `json:"admins,omitempty"`

	// Operators are the groups whose members may also override fans.
	Operators []string `json:"operators,omitempty"`

	// Viewers are the groups whose members may only look.
	Viewers []string `json:"viewers,omitempty"`
}

// Settings are the identity provider as admins see it. The client secret
// never leaves gpsu.
type Settings struct {
	// SecretVault names the client secret's key in Vault, or is nil when the
	// secret is encrypted with the seal key.
	SecretVault *config.VaultSecret

	// Name names the provider on the sign-in page, or is "".
	Name string

	// Issuer is the web client's issuer URL.
	Issuer string

	// ClientID is the web client's ID.
	ClientID string

	// RedirectURL is the web client's callback. The provider must allow it.
	RedirectURL string

	// CLI are the command-line clients.
	CLI []Client

	// Roles map groups to roles.
	Roles Roles

	// Enabled reports that a provider is set.
	Enabled bool
}

// Change is an admin's new identity provider.
type Change struct {
	// SecretVault names the client secret's key in Vault, or is nil.
	SecretVault *config.VaultSecret

	// Secret is a new client secret. It is encrypted with the seal key. ""
	// keeps the current secret.
	Secret secret.Secret

	// Name names the provider on the sign-in page, or is "".
	Name string

	// Issuer is the web client's issuer URL.
	Issuer string

	// ClientID is the web client's ID.
	ClientID string

	// CLI are the command-line clients.
	CLI []Client

	// Roles map groups to roles.
	Roles Roles

	// ConfirmIssuer allows a new issuer. A new issuer signs out every user
	// of the provider.
	ConfirmIssuer bool
}

// document is the provider as the settings table keeps it.
type document struct {
	// SecretVault names the client secret's key in Vault, or is nil.
	SecretVault *config.VaultSecret `json:"secretVault,omitempty"`

	// Name names the provider on the sign-in page.
	Name string `json:"name,omitempty"`

	// Issuer is the web client's issuer URL.
	Issuer string `json:"issuer"`

	// ClientID is the web client's ID.
	ClientID string `json:"clientID"` //nolint:tagliatelle // "ID" is an initialism.

	// KeyID names the seal key that encrypted the secret, or is "".
	KeyID string `json:"keyID,omitempty"` //nolint:tagliatelle // "ID" is an initialism.

	// SealedSecret is the client secret encrypted with the seal key, or nil.
	SealedSecret []byte `json:"sealedSecret,omitempty"`

	// CLI are the command-line clients.
	CLI []Client `json:"cli,omitempty"`

	// Roles map groups to roles.
	Roles Roles `json:"roles"`
}
