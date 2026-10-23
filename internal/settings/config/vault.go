// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// VaultSettings say how gpsu reaches Vault or OpenBao for the secrets that
// name it.
type VaultSettings struct {
	// Timeout bounds each request to Vault.
	Timeout *time.Duration `json:"timeout,omitempty" yaml:"timeout,omitempty"`

	// Auth says how gpsu logs in.
	Auth VaultAuth `json:"auth" yaml:"auth"`

	// Address is Vault's URL. One example is "https://vault.example:8200".
	Address string `json:"address" yaml:"address"`

	// CAFile is the PEM file of the CA Vault's certificate chains to. When
	// it is set, gpsu trusts that CA and no other.
	CAFile string `json:"caFile,omitempty" yaml:"caFile,omitempty"`

	// ServerName overrides the name Vault's certificate must show.
	ServerName string `json:"serverName,omitempty" yaml:"serverName,omitempty"`

	// Namespace is the namespace to work in, or "" for the root.
	Namespace string `json:"namespace,omitempty" yaml:"namespace,omitempty"`

	// AllowHTTP permits an http:// address such as a Vault Agent listener on
	// the loopback address.
	//
	//nolint:tagliatelle // "HTTP" is an initialism.
	AllowHTTP bool `json:"allowHTTP,omitempty" yaml:"allowHTTP,omitempty"`
}

// VaultAuth says how gpsu logs in to Vault.
type VaultAuth struct {
	// Method is "kubernetes", "jwt", "approle", or "token".
	Method string `json:"method" yaml:"method"`

	// Mount is where the auth method is mounted. It defaults to the method's
	// name.
	Mount string `json:"mount,omitempty" yaml:"mount,omitempty"`

	// Role is the role Kubernetes and JWT auth log in as.
	Role string `json:"role,omitempty" yaml:"role,omitempty"`

	// TokenFile holds the JWT for Kubernetes and JWT auth. One example is a
	// projected service account token. For token auth it holds a Vault token.
	// It is read at each login.
	TokenFile string `json:"tokenFile,omitempty" yaml:"tokenFile,omitempty"`

	// RoleID is AppRole's role ID.
	//
	//nolint:tagliatelle // "ID" is an initialism.
	RoleID string `json:"roleID,omitempty" yaml:"roleID,omitempty"`

	// SecretIDFile holds AppRole's secret ID.
	//
	//nolint:tagliatelle // "ID" is an initialism.
	SecretIDFile string `json:"secretIDFile,omitempty" yaml:"secretIDFile,omitempty"`
}

// Resolve validates the settings and reads the CA file.
//
// Parameters:
//   - readFile: reads the CA file and later the auth credentials.
//
// Returns:
//   - *vault.Config: the client's configuration, or nil when s is nil.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *VaultSettings) Resolve(readFile ReadFile) (*vault.Config, error) {
	if s == nil {
		return nil, nil //nolint:nilnil // No vault block is configured, and that is not a failure.
	}

	cfg := vault.Config{
		Auth: vault.Auth{
			Read: readFile, Method: vault.Method(s.Auth.Method), Mount: s.Auth.Mount, Role: s.Auth.Role,
			TokenFile: s.Auth.TokenFile, RoleID: s.Auth.RoleID, SecretIDFile: s.Auth.SecretIDFile,
		},
		Address: s.Address, Namespace: s.Namespace, ServerName: s.ServerName, CA: nil,
		Timeout: vault.DefaultTimeout, AllowHTTP: s.AllowHTTP,
	}

	if s.Timeout != nil {
		if *s.Timeout <= 0 {
			return nil, fmt.Errorf("%w: vault.timeout: %w: %s",
				ErrInvalidSetting, util.ErrNotPositiveDuration, *s.Timeout)
		}

		cfg.Timeout = *s.Timeout
	}

	if s.CAFile != "" {
		ca, err := readFile(s.CAFile)
		if err != nil {
			return nil, fmt.Errorf("%w: vault.caFile: %w", ErrInvalidSetting, err)
		}

		cfg.CA = ca
	}

	err := cfg.Validate()
	if err != nil {
		return nil, fmt.Errorf("%w: vault: %w", ErrInvalidSetting, err)
	}

	return &cfg, nil
}
