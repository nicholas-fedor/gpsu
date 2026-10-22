// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"net/url"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// ClientSettings are which gpsu server a command calls and how it
// authenticates, before validation.
type ClientSettings struct {
	// Server is the server's base URL.
	Server string

	// Token is a personal API token, from [EnvToken].
	Token secret.Secret
}

// Environment variables of the commands that call a gpsu server.
const (
	// EnvServer is the server's base URL.
	EnvServer = "GPSU_SERVER"

	// EnvToken is a personal API token. No flag sets it, so it never shows
	// in a process listing.
	EnvToken = "GPSU_TOKEN"
)

// Errors of the client settings.
var (
	// errServerURL reports a server that is not an http or https URL.
	errServerURL = errors.New("must be an http or https URL such as https://gpsu.example")

	// errNoToken reports a command with nothing to authenticate with.
	errNoToken = errors.New("set $" + EnvToken + " to a personal API token from My account")
)

// LoadClient returns the client settings from the environment.
//
// Parameters:
//   - lookupEnv: reads environment variables.
//
// Returns:
//   - ClientSettings: the settings, not yet validated.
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

// Resolve checks the client settings.
//
// Returns:
//   - client.Config: the server and the token.
//   - error: [ErrInvalidSetting] for a missing or malformed server, or no
//     token.
func (s ClientSettings) Resolve() (client.Config, error) {
	if s.Server == "" {
		return client.Config{}, fmt.Errorf("%w: server: %w", ErrInvalidSetting, errMissing)
	}

	server, err := url.Parse(s.Server)
	if err != nil || (server.Scheme != "http" && server.Scheme != "https") || server.Host == "" {
		return client.Config{}, fmt.Errorf("%w: server %q %w", ErrInvalidSetting, s.Server, errServerURL)
	}

	if s.Token == "" {
		return client.Config{}, fmt.Errorf("%w: %w", ErrInvalidSetting, errNoToken)
	}

	return client.Config{Server: server, Token: s.Token}, nil
}
