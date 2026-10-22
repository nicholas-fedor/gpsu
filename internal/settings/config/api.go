// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// APISettings configure the API and sign-in. Without them, gpsu serves no API.
// The API is never served without sign-in.
type APISettings struct {
	// OIDC configures sign-in.
	OIDC OIDCSettings `json:"oidc" yaml:"oidc"`

	// Listen is the address to listen on, such as ":8080".
	Listen string `json:"listen,omitempty" yaml:"listen,omitempty"`

	// PublicURL is the URL users reach gpsu at, such as
	// "https://gpsu.example.com". It sets the sign-in callback and whether
	// cookies are sent over HTTPS only.
	PublicURL string `json:"publicURL" yaml:"publicURL"` //nolint:tagliatelle // "URL" is an initialism.

	// TrustedProxies are the addresses or CIDR ranges of reverse proxies whose
	// X-Forwarded-For header names the client.
	TrustedProxies []string `json:"trustedProxies,omitempty" yaml:"trustedProxies,omitempty"`

	// Roles map the identity provider's groups to roles.
	Roles RoleSettings `json:"roles" yaml:"roles"`
}

// OIDCSettings configure the OpenID Connect clients.
type OIDCSettings struct {
	// Issuer is the web client's issuer URL, exactly as the provider states
	// it.
	Issuer string `json:"issuer" yaml:"issuer"`

	// ClientID is the web client's ID.
	ClientID string `json:"clientID" yaml:"clientID"` //nolint:tagliatelle // "ID" is an initialism.

	// ClientSecretFile is a file holding the web client's secret.
	ClientSecretFile string `json:"clientSecretFile,omitempty" yaml:"clientSecretFile,omitempty"`

	// ClientSecretVault names the web client's secret's key in Vault, in
	// place of ClientSecretFile.
	ClientSecretVault *VaultSecret `json:"clientSecretVault,omitempty" yaml:"clientSecretVault,omitempty"`

	// CLI are the public clients whose access tokens the API accepts.
	CLI []CLIClient `json:"cli,omitempty" yaml:"cli,omitempty"`
}

// CLIClient is a public client of the command-line tools.
type CLIClient struct {
	// Issuer is the client's issuer URL.
	Issuer string `json:"issuer" yaml:"issuer"`

	// ClientID is the client's ID.
	ClientID string `json:"clientID" yaml:"clientID"` //nolint:tagliatelle // "ID" is an initialism.
}

// RoleSettings map groups to the role a user starts with. An admin may set a
// different role for a user in gpsu.
type RoleSettings struct {
	// Admins are the groups whose members administer gpsu.
	Admins []string `json:"admins,omitempty" yaml:"admins,omitempty"`

	// Operators are the groups whose members may also override fans.
	Operators []string `json:"operators,omitempty" yaml:"operators,omitempty"`

	// Viewers are the groups whose members may only look.
	Viewers []string `json:"viewers,omitempty" yaml:"viewers,omitempty"`
}

// API is the resolved configuration of the API.
type API struct {
	// PublicURL is the URL users reach gpsu at.
	PublicURL *url.URL

	// ClientSecretRef is the web client's secret in Vault, which gpsu reads
	// when it starts. It is nil when the secret came from a file.
	ClientSecretRef *vault.Ref

	// Listen is the address to listen on.
	Listen string

	// Auth configures sign-in.
	Auth auth.Config

	// TrustedProxies are the reverse proxies whose X-Forwarded-For header
	// names the client.
	TrustedProxies []string
}

// DefaultAPIListen is the API's address.
const DefaultAPIListen = ":8080"

// CallbackPath is the sign-in callback's path.
const CallbackPath = "/auth/callback"

// API configuration errors.
var (
	// errPublicURL reports a public URL that is not an absolute HTTP or
	// HTTPS URL of a host.
	errPublicURL = errors.New("must be an http or https URL of a host, with no path, query, or fragment")

	// errNoGroups reports roles with no group.
	errNoGroups = errors.New("map at least one group to a role")

	// errProxy reports a trusted proxy that is not an address or range.
	errProxy = errors.New("not an IP address or CIDR range")
)

// Resolve validates the API settings and reads the client secret from its
// file. A client secret in Vault is left for gpsu to read when it starts.
//
// Parameters:
//   - readFile: reads the client secret file.
//   - secrets: the vault block, or nil when there is none.
//
// Returns:
//   - *API: the API configuration.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *APISettings) Resolve(readFile ReadFile, secrets *vault.Config) (*API, error) {
	publicURL, err := parsePublicURL(s.PublicURL)
	if err != nil {
		return nil, err
	}

	err = checkProxies(s.TrustedProxies)
	if err != nil {
		return nil, err
	}

	clientSecret, err := newSecretRef("api.oidc.clientSecret", s.OIDC.ClientSecretFile, s.OIDC.ClientSecretVault).read(
		readFile, secrets,
	)
	if err != nil {
		return nil, err
	}

	web, err := s.OIDC.web(clientSecret.value)
	if err != nil {
		return nil, err
	}

	cli, err := s.OIDC.cli()
	if err != nil {
		return nil, err
	}

	if len(s.Roles.Admins) == 0 && len(s.Roles.Operators) == 0 && len(s.Roles.Viewers) == 0 {
		return nil, fmt.Errorf("%w: api.roles: %w", ErrInvalidSetting, errNoGroups)
	}

	listen := s.Listen
	if listen == "" {
		listen = DefaultAPIListen
	}

	return &API{
		PublicURL: publicURL, Listen: listen, TrustedProxies: s.TrustedProxies, ClientSecretRef: clientSecret.ref,
		Auth: auth.Config{
			Web: web, RedirectURL: publicURL.String() + CallbackPath, CLI: cli,
			Roles: auth.Roles{Admins: s.Roles.Admins, Operators: s.Roles.Operators, Viewers: s.Roles.Viewers},
		},
	}, nil
}

// cli resolves the command-line clients.
//
// Returns:
//   - []auth.Client: the clients.
//   - error: [ErrInvalidSetting] for a client without an issuer or ID.
func (s *OIDCSettings) cli() ([]auth.Client, error) {
	clients := make([]auth.Client, 0, len(s.CLI))

	for i, client := range s.CLI {
		if client.Issuer == "" || client.ClientID == "" {
			return nil, fmt.Errorf("%w: api.oidc.cli[%d]: issuer and clientID: %w", ErrInvalidSetting, i, errMissing)
		}

		clients = append(clients, auth.Client{Issuer: client.Issuer, ID: client.ClientID, Secret: ""})
	}

	return clients, nil
}

// web resolves the web client.
//
// Parameters:
//   - clientSecret: the client's secret, or "" when gpsu reads it from Vault
//     when it starts.
//
// Returns:
//   - auth.Client: the client.
//   - error: [ErrInvalidSetting] for a missing issuer or client ID.
func (s *OIDCSettings) web(clientSecret secret.Secret) (auth.Client, error) {
	for _, required := range []struct {
		key   string
		value string
	}{
		{key: "issuer", value: s.Issuer},
		{key: "clientID", value: s.ClientID},
	} {
		if required.value == "" {
			return auth.Client{}, fmt.Errorf("%w: api.oidc.%s: %w", ErrInvalidSetting, required.key, errMissing)
		}
	}

	return auth.Client{Issuer: s.Issuer, ID: s.ClientID, Secret: clientSecret}, nil
}

// checkProxies checks that every trusted proxy is an address or range.
//
// Parameters:
//   - proxies: the trusted proxies.
//
// Returns:
//   - error: [ErrInvalidSetting] for the first that is neither.
func checkProxies(proxies []string) error {
	for i, proxy := range proxies {
		_, prefixErr := netip.ParsePrefix(proxy)
		if prefixErr != nil && net.ParseIP(proxy) == nil {
			return fmt.Errorf("%w: api.trustedProxies[%d]: %w: %q", ErrInvalidSetting, i, errProxy, proxy)
		}
	}

	return nil
}

// parsePublicURL parses the public URL: an http or https URL of a host, and
// nothing more.
//
// Parameters:
//   - raw: the URL.
//
// Returns:
//   - *[url.URL]: the URL, without a trailing slash.
//   - error: [ErrInvalidSetting] for any other URL.
func parsePublicURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)

	valid := err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != "" &&
		strings.Trim(parsed.Path, "/") == "" && parsed.RawQuery == "" && parsed.Fragment == "" && parsed.User == nil
	if !valid {
		return nil, fmt.Errorf("%w: api.publicURL: %w: %q", ErrInvalidSetting, errPublicURL, raw)
	}

	parsed.Path = ""

	return parsed, nil
}
