// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// Login is a browser sign-in in progress. The web layer keeps it in the
// session between [Authenticator.Begin] and [Authenticator.Finish].
type Login struct {
	// URL is where to send the browser.
	URL string

	// State binds the callback to this sign-in.
	State string

	// Nonce binds the ID token to this sign-in.
	Nonce string

	// Verifier is the PKCE code verifier.
	Verifier string
}

// webScopes are the scopes the web client asks for. profile carries the
// groups claim.
var webScopes = []string{oidc.ScopeOpenID, "profile", "email"}

// errMismatch reports a callback whose state or ID token whose nonce does
// not match the sign-in.
var errMismatch = errors.New("state or nonce does not match the sign-in")

// errNoIDToken reports a token response without an ID token.
var errNoIDToken = errors.New("token response has no ID token")

// Begin starts a browser sign-in.
//
// Parameters:
//   - ctx: carries values. Discovery has its own deadline.
//
// Returns:
//   - Login: the sign-in, with the URL to send the browser to.
//   - error: [ErrUnavailable] while the provider cannot be reached.
func (a *Authenticator) Begin(ctx context.Context) (Login, error) {
	config, err := a.webConfig(ctx)
	if err != nil {
		return Login{}, err
	}

	login := Login{URL: "", State: rand.Text(), Nonce: rand.Text(), Verifier: oauth2.GenerateVerifier()}

	login.URL = config.AuthCodeURL(login.State, oidc.Nonce(login.Nonce), oauth2.S256ChallengeOption(login.Verifier))

	return login, nil
}

// Finish completes a browser sign-in from its callback.
//
// Parameters:
//   - ctx: carries values. Requests have their own deadline.
//   - login: the sign-in Begin started.
//   - state: the callback's state parameter.
//   - code: the callback's authorization code.
//
// Returns:
//   - Principal: the signed-in user.
//   - error: [ErrUnauthenticated] for a callback or token that does not
//     verify, [ErrNoRole], or [ErrUnavailable].
func (a *Authenticator) Finish(ctx context.Context, login Login, state, code string) (Principal, error) {
	if login.State == "" || subtle.ConstantTimeCompare([]byte(login.State), []byte(state)) != 1 {
		return Principal{}, fmt.Errorf("%w: %w", ErrUnauthenticated, errMismatch)
	}

	config, err := a.webConfig(ctx)
	if err != nil {
		return Principal{}, err
	}

	idToken, err := a.exchange(ctx, config, login, code)
	if err != nil {
		return Principal{}, err
	}

	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(login.Nonce)) != 1 {
		return Principal{}, fmt.Errorf("%w: %w", ErrUnauthenticated, errMismatch)
	}

	var tokenClaims claims

	err = idToken.Claims(&tokenClaims)
	if err != nil {
		return Principal{}, fmt.Errorf("%w: read claims: %w", ErrUnauthenticated, err)
	}

	return a.cfg.principal(idToken.Subject, &tokenClaims)
}

// exchange trades an authorization code for its ID token and verifies it.
//
// Parameters:
//   - ctx: carries values. Requests have their own deadline.
//   - config: the web client's configuration.
//   - login: the sign-in, for its PKCE verifier.
//   - code: the authorization code.
//
// Returns:
//   - *oidc.IDToken: the verified ID token. Its nonce is not yet checked.
//   - error: [ErrUnauthenticated] or [ErrUnavailable].
func (a *Authenticator) exchange(
	ctx context.Context, config *oauth2.Config, login Login, code string,
) (*oidc.IDToken, error) {
	requestCtx, cancel := a.requestContext(ctx)
	defer cancel()

	token, err := config.Exchange(requestCtx, code, oauth2.VerifierOption(login.Verifier))
	if err != nil {
		return nil, fmt.Errorf("%w: exchange code: %w", ErrUnauthenticated, err)
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return nil, fmt.Errorf("%w: %w", ErrUnauthenticated, errNoIDToken)
	}

	discovered, err := a.provider(ctx, a.cfg.Web.Issuer)
	if err != nil {
		return nil, err
	}

	verifier := discovered.Verifier(&oidc.Config{
		ClientID: a.cfg.Web.ID, SupportedSigningAlgs: nil, SkipClientIDCheck: false, SkipExpiryCheck: false,
		SkipIssuerCheck: false, InsecureSkipSignatureCheck: false, Now: a.now,
	})

	idToken, err := verifier.Verify(requestCtx, rawIDToken)
	if err != nil {
		return nil, fmt.Errorf("%w: verify ID token: %w", ErrUnauthenticated, err)
	}

	return idToken, nil
}

// webConfig returns the web client's OAuth 2.0 configuration.
//
// Parameters:
//   - ctx: carries values.
//
// Returns:
//   - *oauth2.Config: the configuration.
//   - error: [ErrUnavailable] while the provider cannot be reached.
func (a *Authenticator) webConfig(ctx context.Context) (*oauth2.Config, error) {
	discovered, err := a.provider(ctx, a.cfg.Web.Issuer)
	if err != nil {
		return nil, err
	}

	return &oauth2.Config{
		ClientID:     a.cfg.Web.ID,
		ClientSecret: string(a.cfg.Web.Secret),
		Endpoint:     discovered.Endpoint(),
		RedirectURL:  a.cfg.RedirectURL,
		Scopes:       webScopes,
	}, nil
}
