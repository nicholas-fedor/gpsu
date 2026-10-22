// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"fmt"
	"net/url"

	"github.com/spf13/pflag"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// Client holds the flags of one command that calls a gpsu server.
type Client struct {
	// set is the flag set the flags were bound to, used to tell which flags
	// the user passed.
	set *pflag.FlagSet

	// Server is the --server value.
	Server string
}

// FlagServer is the server URL flag.
const FlagServer = "server"

// Bind registers the client flags on a flag set.
//
// Parameters:
//   - set: the command's flag set.
func (c *Client) Bind(set *pflag.FlagSet) {
	c.set = set

	set.StringVar(&c.Server, FlagServer, "", "gpsu server URL, such as https://gpsu.example ($"+config.EnvServer+")")
}

// Resolve loads the client settings from the environment and applies the
// flags the user passed. The stored sign-in fills in what they leave out.
//
// Parameters:
//   - lookupEnv: reads environment variables.
//   - store: keeps the sign-in.
//
// Returns:
//   - client.Config: the server and the token.
//   - error: [config.ErrInvalidSetting] for a missing or invalid value.
func (c *Client) Resolve(lookupEnv config.LookupEnv, store *credentials.Store) (client.Config, error) {
	cfg, err := c.settings(lookupEnv).Resolve(store)
	if err != nil {
		return client.Config{}, fmt.Errorf("client settings: %w", err)
	}

	return cfg, nil
}

// ResolveServer resolves only the server, for a command that signs in.
//
// Parameters:
//   - lookupEnv: reads environment variables.
//   - store: keeps the sign-in.
//
// Returns:
//   - *[url.URL]: the server.
//   - error: [config.ErrInvalidSetting] for a missing or invalid server.
func (c *Client) ResolveServer(lookupEnv config.LookupEnv, store *credentials.Store) (*url.URL, error) {
	server, err := c.settings(lookupEnv).ResolveServer(store)
	if err != nil {
		return nil, fmt.Errorf("client settings: %w", err)
	}

	return server, nil
}

// settings loads the environment and applies the server flag when passed.
//
// Parameters:
//   - lookupEnv: reads environment variables.
//
// Returns:
//   - config.ClientSettings: the settings.
func (c *Client) settings(lookupEnv config.LookupEnv) config.ClientSettings {
	settings := config.LoadClient(lookupEnv)

	if c.set != nil && c.set.Changed(FlagServer) {
		settings.Server = c.Server
	}

	return settings
}
