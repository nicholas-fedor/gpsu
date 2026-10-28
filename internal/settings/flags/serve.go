// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"fmt"
	"strconv"

	"github.com/spf13/pflag"

	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// Serve binds the serve command's flags. Each startup setting has a flag. It
// overrides the setting's environment variable.
type Serve struct {
	// set is the flag set the flags are bound to.
	set *pflag.FlagSet

	// text holds each startup flag's value by environment variable.
	text map[string]*string

	// switches holds each startup switch's value by environment variable.
	switches map[string]*bool

	// Passive is the --passive value.
	Passive bool
}

// FlagPassive runs every server in passive mode.
const FlagPassive = "passive"

// Bind defines the flags on a flag set.
//
// Parameters:
//   - set: the command's flag set.
func (s *Serve) Bind(set *pflag.FlagSet) {
	s.BindStartup(set)

	set.BoolVar(&s.Passive, FlagPassive, false,
		"decide and record fan speeds for every server without sending any fan command")
}

// BindStartup defines only the startup settings' flags on a flag set. A
// command that reads gpsu serve's settings without serving uses it.
//
// Parameters:
//   - set: the command's flag set.
func (s *Serve) BindStartup(set *pflag.FlagSet) {
	s.set, s.text, s.switches = set, map[string]*string{}, map[string]*bool{}

	for _, variable := range config.Variables() {
		usage := variable.Usage + " ($" + variable.Env + ")"

		if variable.Switch {
			s.switches[variable.Env] = set.Bool(variable.Flag, false, usage)

			continue
		}

		s.text[variable.Env] = set.String(variable.Flag, variable.Default, usage)
	}
}

// Resolve reads the startup settings and validates them. A flag wins over
// the environment. The environment wins over the default. --passive puts
// every server in passive mode.
//
// Parameters:
//   - lookupEnv: reads the environment.
//   - readFile: reads the files that hold secrets.
//
// Returns:
//   - config.Serve: the resolved configuration.
//   - error: [config.ErrInvalidSetting] describing the first problem.
func (s *Serve) Resolve(lookupEnv config.LookupEnv, readFile config.ReadFile) (config.Serve, error) {
	startup := config.LoadStartup(lookupEnv)

	for _, variable := range config.Variables() {
		if s.set == nil || !s.set.Changed(variable.Flag) {
			continue
		}

		if variable.Switch {
			startup[variable.Env] = strconv.FormatBool(*s.switches[variable.Env])

			continue
		}

		startup[variable.Env] = *s.text[variable.Env]
	}

	serve, err := startup.Resolve(readFile)
	if err != nil {
		return config.Serve{}, fmt.Errorf("startup settings: %w", err)
	}

	serve.Passive = s.Passive

	return serve, nil
}
