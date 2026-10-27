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
)

// APISettings configure the API and the web UI. Without them, gpsu serves no
// API. Sign-in is managed in gpsu.
type APISettings struct {
	// Listen is the address to listen on. One example is ":8080".
	Listen string `json:"listen,omitempty" yaml:"listen,omitempty"`

	// PublicURL is the URL users reach gpsu at. One example is
	// "https://gpsu.example.com". It sets the sign-in callback and whether
	// cookies are sent over HTTPS only.
	PublicURL string `json:"publicURL" yaml:"publicURL"` //nolint:tagliatelle // "URL" is an initialism.

	// TrustedProxies are the addresses or CIDR ranges of reverse proxies whose
	// X-Forwarded-For header names the client.
	TrustedProxies []string `json:"trustedProxies,omitempty" yaml:"trustedProxies,omitempty"`
}

// API is the resolved configuration of the API.
type API struct {
	// PublicURL is the URL users reach gpsu at.
	PublicURL *url.URL

	// Listen is the address to listen on.
	Listen string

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

	// errProxy reports a trusted proxy that is not an address or range.
	errProxy = errors.New("not an IP address or CIDR range")
)

// Resolve validates the API settings.
//
// Returns:
//   - *API: the API configuration.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *APISettings) Resolve() (*API, error) {
	publicURL, err := parsePublicURL(s.PublicURL)
	if err != nil {
		return nil, err
	}

	err = checkProxies(s.TrustedProxies)
	if err != nil {
		return nil, err
	}

	listen := s.Listen
	if listen == "" {
		listen = DefaultAPIListen
	}

	return &API{PublicURL: publicURL, Listen: listen, TrustedProxies: s.TrustedProxies}, nil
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

// parsePublicURL parses the public URL. It must be an http or https URL of a
// host and nothing more.
//
// Parameters:
//   - raw: the URL.
//
// Returns:
//   - *[url.URL]: the URL without a trailing slash.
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
