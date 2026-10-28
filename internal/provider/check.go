// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package provider

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// maxName is the longest provider name, in characters.
const maxName = 60

// checked checks a change and builds its provider without the secret. It
// trims spaces. It drops empty and repeated groups.
//
// Parameters:
//   - change: the change.
//
// Returns:
//   - document: the provider without its secret.
//   - error: [ErrInvalid] saying what to fix.
func checked(change *Change) (document, error) {
	doc := document{
		SecretVault: nil, Name: strings.TrimSpace(change.Name), Issuer: strings.TrimSpace(change.Issuer),
		ClientID: strings.TrimSpace(change.ClientID), KeyID: "", SealedSecret: nil, CLI: nil,
		Roles: Roles{
			Admins: groupsOf(change.Roles.Admins), Operators: groupsOf(change.Roles.Operators),
			Viewers: groupsOf(change.Roles.Viewers),
		},
	}

	switch {
	case len([]rune(doc.Name)) > maxName:
		return document{}, invalid(fmt.Sprintf("the name has at most %d characters", maxName))
	case !isIssuer(doc.Issuer):
		return document{}, invalid("the issuer must be an http or https URL")
	case doc.ClientID == "":
		return document{}, invalid("enter the client ID")
	default:
	}

	cli, err := cliOf(change.CLI, &doc)
	if err != nil {
		return document{}, err
	}

	doc.CLI = cli

	return doc, nil
}

// cliOf checks the command-line clients and trims them.
//
// Parameters:
//   - clients: the clients as entered.
//   - web: the provider with its web client.
//
// Returns:
//   - []Client: the clients, or nil for none.
//   - error: [ErrInvalid] saying what to fix.
func cliOf(clients []Client, web *document) ([]Client, error) {
	var kept []Client

	for _, client := range clients {
		next := Client{Issuer: strings.TrimSpace(client.Issuer), ClientID: strings.TrimSpace(client.ClientID)}

		switch {
		case !isIssuer(next.Issuer) || next.ClientID == "":
			return nil, invalid("each command-line client needs an issuer URL and a client ID")
		case slices.Contains(kept, next):
			return nil, invalid("a command-line client is listed twice")
		case next.ClientID == web.ClientID && next.Issuer == web.Issuer:
			return nil, invalid("a command-line client needs its own client, not the web client")
		default:
		}

		kept = append(kept, next)
	}

	return kept, nil
}

// groupsOf trims a role's groups. It drops empty and repeated ones.
//
// Parameters:
//   - groups: the groups as entered.
//
// Returns:
//   - []string: the groups, or nil for none.
func groupsOf(groups []string) []string {
	var kept []string

	for _, group := range groups {
		group = strings.TrimSpace(group)
		if group != "" && !slices.Contains(kept, group) {
			kept = append(kept, group)
		}
	}

	return kept
}

// invalid returns an [ErrInvalid] that says what to fix.
//
// Parameters:
//   - reason: what to fix.
//
// Returns:
//   - error: the error.
func invalid(reason string) error {
	return refusal.Newf(ErrInvalid, "%s", reason)
}

// isIssuer reports whether text is an absolute http or https URL of a host.
//
// Parameters:
//   - text: the URL.
//
// Returns:
//   - bool: true for an issuer URL.
func isIssuer(text string) bool {
	parsed, err := url.Parse(text)

	return err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != "" &&
		parsed.RawQuery == "" && parsed.Fragment == ""
}
