// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/pflag"

	providerClient "github.com/nicholas-fedor/gpsu/internal/client/provider"
	"github.com/nicholas-fedor/gpsu/internal/provider"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// Provider binds the flags that set the identity provider. Only the flags
// given change anything.
type Provider struct {
	// set is the flag set the flags are bound to.
	set *pflag.FlagSet

	// Name names the provider on the sign-in page.
	Name string

	// Issuer is the web client's issuer URL.
	Issuer string

	// ClientID is the web client's ID.
	ClientID string

	// SecretVault names the client secret's key in Vault.
	SecretVault string

	// CLI are the command-line clients as ISSUER#CLIENT_ID.
	CLI []string

	// Admins are the groups of admins.
	Admins []string

	// Operators are the groups of operators.
	Operators []string

	// Viewers are the groups of viewers.
	Viewers []string

	// NewSecret asks for a new client secret.
	NewSecret bool

	// Yes allows a new issuer.
	Yes bool
}

// Provider flag names.
const (
	// FlagName names the provider on the sign-in page.
	FlagName = "name"

	// FlagIssuer is the web client's issuer URL.
	FlagIssuer = "issuer"

	// FlagClientID is the web client's ID.
	FlagClientID = "client-id"

	// FlagClientSecret asks for a new client secret.
	FlagClientSecret = "client-secret"

	// FlagClientSecretVault names the client secret's key in Vault.
	FlagClientSecretVault = "client-secret-vault"

	// FlagCLIClient adds a command-line client.
	FlagCLIClient = "cli-client"

	// FlagAdmins are the groups of admins.
	FlagAdmins = "admins"

	// FlagOperators are the groups of operators.
	FlagOperators = "operators"

	// FlagViewers are the groups of viewers.
	FlagViewers = "viewers"

	// FlagYes allows a change that signs out the provider's users.
	FlagYes = "yes"
)

// errCLIClient reports a command-line client that is not ISSUER#CLIENT_ID.
var errCLIClient = errors.New("must be ISSUER#CLIENT_ID")

// Bind defines the flags on a flag set.
//
// Parameters:
//   - set: the command's flag set.
func (p *Provider) Bind(set *pflag.FlagSet) {
	p.set = set

	set.StringVar(&p.Name, FlagName, "", "the name on the sign-in page's button such as Authentik")
	set.StringVar(&p.Issuer, FlagIssuer, "", "the web client's issuer URL exactly as the provider states it")
	set.StringVar(&p.ClientID, FlagClientID, "", "the web client's ID")
	set.BoolVar(&p.NewSecret, FlagClientSecret, false, "ask for a new client secret and encrypt it with the seal key")
	set.StringVar(&p.SecretVault, FlagClientSecretVault, "",
		"read the client secret from this key in Vault as [MOUNT:]PATH#KEY")
	set.StringArrayVar(&p.CLI, FlagCLIClient, nil,
		"a command-line client as ISSUER#CLIENT_ID. Repeat it for several. They replace the clients. none removes them")
	set.StringSliceVar(&p.Admins, FlagAdmins, nil, "the groups whose members are admins. none maps no group")
	set.StringSliceVar(&p.Operators, FlagOperators, nil, "the groups whose members are operators. none maps no group")
	set.StringSliceVar(&p.Viewers, FlagViewers, nil, "the groups whose members are viewers. none maps no group")
	set.BoolVar(&p.Yes, FlagYes, false, "allow a new issuer, which signs out every user of the provider")
}

// Resolve turns the flags given into edits.
//
// Returns:
//   - providerClient.Edits: the edits.
//   - error: a value that does not parse. It wraps
//     [config.ErrInvalidSetting].
func (p *Provider) Resolve() (providerClient.Edits, error) {
	edits := providerClient.Edits{
		SecretVault: nil, Name: nil, Issuer: nil, ClientID: nil, CLI: nil, Admins: nil, Operators: nil,
		Viewers: nil, NewSecret: p.NewSecret, ConfirmIssuer: p.Yes,
	}

	for name, field := range map[string]struct {
		value  *string
		target **string
	}{
		FlagName: {&p.Name, &edits.Name}, FlagIssuer: {&p.Issuer, &edits.Issuer},
		FlagClientID: {&p.ClientID, &edits.ClientID},
	} {
		if p.changed(name) {
			*field.target = field.value
		}
	}

	for name, field := range map[string]struct {
		value  *[]string
		target **[]string
	}{
		FlagAdmins: {&p.Admins, &edits.Admins}, FlagOperators: {&p.Operators, &edits.Operators},
		FlagViewers: {&p.Viewers, &edits.Viewers},
	} {
		if p.changed(name) {
			groups := groupsOf(*field.value)

			*field.target = &groups
		}
	}

	err := p.secretAndClients(&edits)
	if err != nil {
		return providerClient.Edits{}, fmt.Errorf("%w: %w", config.ErrInvalidSetting, err)
	}

	return edits, nil
}

// changed reports whether a flag was given.
//
// Parameters:
//   - name: the flag.
//
// Returns:
//   - bool: true when it was given.
func (p *Provider) changed(name string) bool {
	return p.set != nil && p.set.Changed(name)
}

// secretAndClients parses the client secret's key in Vault and the
// command-line clients.
//
// Parameters:
//   - edits: the edits they go into.
//
// Returns:
//   - error: a value that does not parse.
func (p *Provider) secretAndClients(edits *providerClient.Edits) error {
	if p.changed(FlagClientSecretVault) {
		vault, err := config.ParseVaultSecret(p.SecretVault)
		if err != nil {
			return fmt.Errorf("--%s: %w", FlagClientSecretVault, err)
		}

		edits.SecretVault = vault
	}

	if !p.changed(FlagCLIClient) {
		return nil
	}

	clients := []provider.Client{}

	for _, value := range p.CLI {
		if value == valueNone {
			continue
		}

		issuer, clientID, found := strings.Cut(value, "#")
		if !found || issuer == "" || clientID == "" {
			return fmt.Errorf("--%s %q: %w", FlagCLIClient, value, errCLIClient)
		}

		clients = append(clients, provider.Client{Issuer: issuer, ClientID: clientID})
	}

	edits.CLI = &clients

	return nil
}

// groupsOf returns a role's groups. none maps no group.
//
// Parameters:
//   - values: the groups as given.
//
// Returns:
//   - []string: the groups.
func groupsOf(values []string) []string {
	groups := []string{}

	for _, value := range values {
		if value != valueNone {
			groups = append(groups, value)
		}
	}

	return groups
}
