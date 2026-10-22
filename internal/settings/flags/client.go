// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"fmt"

	"github.com/spf13/pflag"

	"github.com/nicholas-fedor/gpsu/internal/client"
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
// flags the user passed.
//
// Parameters:
//   - lookupEnv: reads environment variables.
//
// Returns:
//   - client.Config: the server and the token.
//   - error: [config.ErrInvalidSetting] for a missing or invalid value.
func (c *Client) Resolve(lookupEnv config.LookupEnv) (client.Config, error) {
	settings := config.LoadClient(lookupEnv)

	if c.set != nil && c.set.Changed(FlagServer) {
		settings.Server = c.Server
	}

	cfg, err := settings.Resolve()
	if err != nil {
		return client.Config{}, fmt.Errorf("client settings: %w", err)
	}

	return cfg, nil
}
