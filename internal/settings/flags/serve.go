// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"fmt"

	"github.com/spf13/pflag"

	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// Serve binds the serve command's flags.
type Serve struct {
	// set is the flag set the flags are bound to.
	set *pflag.FlagSet

	// Config is the --config value.
	Config string

	// Observe is the --observe value.
	Observe bool
}

// Flag names of the serve command.
const (
	// FlagConfig names the configuration file.
	FlagConfig = "config"

	// FlagObserve runs every server in observe mode.
	FlagObserve = "observe"
)

// Bind defines the flags on a flag set.
//
// Parameters:
//   - set: the command's flag set.
func (s *Serve) Bind(set *pflag.FlagSet) {
	s.BindConfig(set)

	set.BoolVar(&s.Observe, FlagObserve, false,
		"decide and record fan speeds for every server without sending any fan command")
}

// BindConfig defines only --config on a flag set. A command that reads gpsu
// serve's configuration without serving uses it.
//
// Parameters:
//   - set: the command's flag set.
func (s *Serve) BindConfig(set *pflag.FlagSet) {
	s.set = set

	set.StringVar(&s.Config, FlagConfig, config.DefaultConfigFile, "configuration file ($"+config.EnvConfig+")")
}

// Resolve finds the configuration file and loads it. The flag wins over the
// environment. The environment wins over the default. --observe puts every
// server in observe mode.
//
// Parameters:
//   - lookupEnv: reads the environment.
//   - readFile: reads the configuration and password files.
//
// Returns:
//   - config.Serve: the resolved configuration.
//   - error: [config.ErrInvalidSetting] describing the first problem.
func (s *Serve) Resolve(lookupEnv config.LookupEnv, readFile config.ReadFile) (config.Serve, error) {
	path := config.DefaultConfigFile

	if value, ok := lookupEnv(config.EnvConfig); ok {
		path = value
	}

	if s.set != nil && s.set.Changed(FlagConfig) {
		path = s.Config
	}

	serve, err := config.LoadServe(path, readFile)
	if err != nil {
		return config.Serve{}, fmt.Errorf("load configuration: %w", err)
	}

	serve.Observe = s.Observe

	return serve, nil
}
