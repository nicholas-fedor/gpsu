// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
)

// jwtParts is how many dot-separated parts a signed JWT has (RFC 7519 §3).
const jwtParts = 3

// errMalformed reports a bearer token that is not a signed JWT.
var errMalformed = errors.New("token is not a signed JWT")

// errIssuer reports a bearer token from an issuer no command-line client
// uses.
var errIssuer = errors.New("token issuer is not trusted")

// errAudience reports a bearer token issued to no command-line client.
var errAudience = errors.New("token was not issued to a command-line client")

// CLIClients returns the public clients the command line signs in through.
//
// Returns:
//   - []Client: the clients. They hold no secret.
func (a *Authenticator) CLIClients() []Client {
	clients := make([]Client, 0, len(a.cfg.CLI))
	for _, client := range a.cfg.CLI {
		clients = append(clients, Client{Issuer: client.Issuer, ID: client.ID, Secret: ""})
	}

	return clients
}

// Enabled reports that the authenticator has an identity provider. It
// always has one.
//
// Returns:
//   - bool: true.
func (*Authenticator) Enabled() bool {
	return true
}

// Name names the provider on the sign-in page.
//
// Returns:
//   - string: the name, or "" for a generic name.
func (a *Authenticator) Name() string {
	return a.cfg.Name
}

// Bearer verifies a command-line client's access token.
//
// The token's issuer is read before verification. It only picks which
// provider's keys verify the token. The signature, issuer, expiry, and
// audience are then all checked.
//
// Parameters:
//   - ctx: carries values. Key requests have their own deadline.
//   - raw: the token.
//
// Returns:
//   - Identity: the token's user.
//   - error: [ErrUnauthenticated] for a token that does not verify, or
//     [ErrUnavailable].
func (a *Authenticator) Bearer(ctx context.Context, raw string) (Identity, error) {
	issuer, err := unverifiedIssuer(raw)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrUnauthenticated, err)
	}

	var clientIDs []string

	for _, client := range a.cfg.CLI {
		if client.Issuer == issuer {
			clientIDs = append(clientIDs, client.ID)
		}
	}

	if len(clientIDs) == 0 {
		return Identity{}, fmt.Errorf("%w: %w", ErrUnauthenticated, errIssuer)
	}

	discovered, err := a.provider(ctx, issuer)
	if err != nil {
		return Identity{}, err
	}

	requestCtx, cancel := a.requestContext(ctx)
	defer cancel()

	// The verifier checks a single client ID. The audience is checked below
	// against every command-line client of the issuer.
	verifier := discovered.Verifier(&oidc.Config{
		ClientID: "", SupportedSigningAlgs: nil, SkipClientIDCheck: true, SkipExpiryCheck: false,
		SkipIssuerCheck: false, InsecureSkipSignatureCheck: false, Now: a.now,
	})

	token, err := verifier.Verify(requestCtx, raw)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: verify token: %w", ErrUnauthenticated, err)
	}

	var tokenClaims claims

	err = token.Claims(&tokenClaims)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: read claims: %w", ErrUnauthenticated, err)
	}

	issuedTo := func(id string) bool {
		return slices.Contains(token.Audience, id) || tokenClaims.AuthorizedParty == id
	}

	if !slices.ContainsFunc(clientIDs, issuedTo) {
		return Identity{}, fmt.Errorf("%w: %w", ErrUnauthenticated, errAudience)
	}

	return a.cfg.identity(token, &tokenClaims)
}

// unverifiedIssuer reads a JWT's issuer without verifying it.
//
// Parameters:
//   - raw: the token.
//
// Returns:
//   - string: the iss claim.
//   - error: errMalformed for a token that is not a JWT.
func unverifiedIssuer(raw string) (string, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != jwtParts {
		return "", errMalformed
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", fmt.Errorf("%w: %w", errMalformed, err)
	}

	var claims struct {
		Issuer string `json:"iss"` //nolint:tagliatelle // RFC 7519 §4.1.1.
	}

	err = json.Unmarshal(payload, &claims)
	if err != nil || claims.Issuer == "" {
		return "", errMalformed
	}

	return claims.Issuer, nil
}
