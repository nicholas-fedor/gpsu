// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// ClientSettings are which gpsu server a command calls and how it
// authenticates. They are not yet validated.
type ClientSettings struct {
	// Server is the server's base URL.
	Server string

	// Token is a personal API token. It comes from [EnvToken].
	Token secret.Secret
}

// Environment variables of the commands that call a gpsu server.
const (
	// EnvServer is the server's base URL.
	EnvServer = "GPSU_SERVER"

	// EnvToken is a personal API token. No flag sets it. That way it never
	// shows in a process listing.
	EnvToken = "GPSU_TOKEN"
)

// Errors of the client settings.
var (
	// errServerURL reports a server that is not an http or https URL.
	errServerURL = errors.New("must be an http or https URL such as https://gpsu.example")

	// errNoToken reports a command with nothing to authenticate with.
	errNoToken = errors.New("sign in with gpsu login, or set $" + EnvToken + " to a personal API token")
)

// LoadClient returns the client settings from the environment.
//
// Parameters:
//   - lookupEnv: reads environment variables.
//
// Returns:
//   - ClientSettings: the settings. They are not yet validated.
func LoadClient(lookupEnv LookupEnv) ClientSettings {
	settings := ClientSettings{Server: "", Token: ""}

	if value, ok := lookupEnv(EnvServer); ok {
		settings.Server = value
	}

	if value, ok := lookupEnv(EnvToken); ok {
		settings.Token = secret.Secret(value)
	}

	return settings
}

// Resolve checks the client settings. The server comes from the settings.
// Otherwise it comes from the stored sign-in. A personal API token wins over
// the stored sign-in. The stored sign-in only applies to its own server.
//
// Parameters:
//   - store: keeps the sign-in.
//
// Returns:
//   - client.Config: the server and the token.
//   - error: [ErrInvalidSetting] for a missing or malformed server or for no
//     token. A stored sign-in that cannot be read is an error too.
func (s ClientSettings) Resolve(store *credentials.Store) (client.Config, error) {
	stored, err := store.Load()
	if errors.Is(err, credentials.ErrSignedOut) {
		stored = credentials.Credentials{}
	} else if err != nil {
		return client.Config{}, fmt.Errorf("read the sign-in: %w", err)
	}

	server, err := s.server(stored.Server)
	if err != nil {
		return client.Config{}, err
	}

	switch {
	case s.Token != "":
		return client.Config{Server: server, Tokens: client.Static(s.Token)}, nil
	case stored.Server != "" && stored.Server == server.String():
		return client.Config{Server: server, Tokens: credentials.NewSource(store, &stored, nil)}, nil
	default:
		return client.Config{}, fmt.Errorf("%w: %w", ErrInvalidSetting, errNoToken)
	}
}

// ResolveServer checks the server of a command that signs in. It comes from
// the settings. Otherwise it comes from the stored sign-in.
//
// Parameters:
//   - store: keeps the sign-in.
//
// Returns:
//   - *[url.URL]: the server.
//   - error: [ErrInvalidSetting] for a missing or malformed server.
func (s ClientSettings) ResolveServer(store *credentials.Store) (*url.URL, error) {
	stored, err := store.Load()
	if err != nil {
		stored = credentials.Credentials{}
	}

	return s.server(stored.Server)
}

// server parses the server's URL. It falls back to the stored server when the
// settings name none. A trailing slash is dropped. That way the same server
// always reads the same.
//
// Parameters:
//   - fallback: the stored server, or "".
//
// Returns:
//   - *[url.URL]: the server.
//   - error: [ErrInvalidSetting] for a missing or malformed server.
func (s ClientSettings) server(fallback string) (*url.URL, error) {
	raw := s.Server
	if raw == "" {
		raw = fallback
	}

	if raw == "" {
		return nil, fmt.Errorf("%w: server: %w", ErrInvalidSetting, errMissing)
	}

	server, err := url.Parse(raw)
	if err != nil || (server.Scheme != "http" && server.Scheme != "https") || server.Host == "" {
		return nil, fmt.Errorf("%w: server %q %w", ErrInvalidSetting, raw, errServerURL)
	}

	server.Path = strings.TrimSuffix(server.Path, "/")

	return server, nil
}
