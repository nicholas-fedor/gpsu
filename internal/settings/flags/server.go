// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/pflag"

	serverClient "github.com/nicholas-fedor/gpsu/internal/client/server"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// Server holds the flags of one command that adds or changes a server.
type Server struct {
	// set is the flag set the flags were bound to. It tells which flags the
	// user passed.
	set *pflag.FlagSet

	// File is the --file value.
	File string

	// Host is the --host value.
	Host string

	// Username is the --username value.
	Username string

	// Template is the --template value.
	Template string

	// Privilege is the --privilege value.
	Privilege string

	// PasswordVault is the --password-vault value.
	PasswordVault string

	// Hysteresis is the --hysteresis value.
	Hysteresis float64

	// Observe is the --observe value.
	Observe bool

	// NewPassword is the --password value.
	NewPassword bool
}

// Server flag names. The host, username, and observe flags share their names
// with the probe and serve commands' flags.
const (
	// FlagFile reads every setting from a YAML file.
	FlagFile = "file"

	// FlagTemplate is the policy the server starts from.
	FlagTemplate = "template"

	// FlagPrivilege is the session privilege level.
	FlagPrivilege = "privilege"

	// FlagPasswordVault names the password's key in Vault.
	FlagPasswordVault = "password-vault"

	// FlagHysteresis overrides the template's hysteresis.
	FlagHysteresis = "hysteresis"

	// FlagPassword asks for a new password.
	FlagPassword = "password"
)

// errVaultKey reports a --password-vault value without both a path and a key.
var errVaultKey = errors.New("--password-vault takes PATH#KEY")

// Bind registers the flags that set a server's settings on a flag set.
//
// Parameters:
//   - set: the command's flag set.
func (s *Server) Bind(set *pflag.FlagSet) {
	s.set = set

	set.StringVarP(&s.File, FlagFile, "f", "", "a YAML file of every setting. The other flags apply over it")
	set.StringVar(&s.Host, FlagHost, "", "the BMC's address with an optional port")
	set.StringVar(&s.Username, FlagUsername, "", "the BMC user name")
	set.StringVar(&s.Template, FlagTemplate, "", "the policy the server starts from such as quiet or balanced")
	set.StringVar(&s.Privilege, FlagPrivilege, "", "user, operator, or administrator (default administrator)")
	set.StringVar(&s.PasswordVault, FlagPasswordVault, "",
		"read the password from this key in Vault as PATH#KEY in place of a sealed one")
	set.Float64Var(&s.Hysteresis, FlagHysteresis, 0, "degrees the temperature must fall before the fans slow")
	set.BoolVar(&s.Observe, FlagObserve, false, "decide and record fan speeds without sending any fan command")
}

// BindPassword registers the flag that asks for a new password on a flag set.
//
// Parameters:
//   - set: the command's flag set.
func (s *Server) BindPassword(set *pflag.FlagSet) {
	set.BoolVar(&s.NewPassword, FlagPassword, false, "ask for a new BMC password and seal it")
}

// Resolve reads the flags the user passed as edits.
//
// Returns:
//   - serverClient.Edits: the edits.
//   - error: [config.ErrInvalidSetting] for a --password-vault value
//     without a path or a key.
func (s *Server) Resolve() (serverClient.Edits, error) {
	edits := serverClient.Edits{
		Host: nil, Username: nil, Template: nil, Privilege: nil, Hysteresis: nil, Observe: nil, PasswordVault: nil,
		File: s.File, NewPassword: s.NewPassword,
	}

	for _, field := range []struct {
		target **string
		value  *string
		name   string
	}{
		{target: &edits.Host, value: &s.Host, name: FlagHost},
		{target: &edits.Username, value: &s.Username, name: FlagUsername},
		{target: &edits.Template, value: &s.Template, name: FlagTemplate},
		{target: &edits.Privilege, value: &s.Privilege, name: FlagPrivilege},
	} {
		if s.changed(field.name) {
			*field.target = field.value
		}
	}

	if s.changed(FlagHysteresis) {
		edits.Hysteresis = &s.Hysteresis
	}

	if s.changed(FlagObserve) {
		edits.Observe = &s.Observe
	}

	if s.changed(FlagPasswordVault) {
		path, key, ok := strings.Cut(s.PasswordVault, "#")
		if !ok || path == "" || key == "" {
			return serverClient.Edits{}, fmt.Errorf("%w: %w", config.ErrInvalidSetting, errVaultKey)
		}

		edits.PasswordVault = &config.VaultSecret{Mount: "", Path: path, Key: key}
	}

	return edits, nil
}

// changed reports whether the user passed a flag.
//
// Parameters:
//   - name: the flag's name.
//
// Returns:
//   - bool: true for a flag passed.
func (s *Server) changed(name string) bool {
	return s.set != nil && s.set.Changed(name)
}
