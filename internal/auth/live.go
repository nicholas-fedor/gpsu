// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"errors"
	"sync/atomic"
)

// Live is the authenticator of the identity provider set now. An admin can
// set, change, or remove the provider while gpsu runs. Each call uses the
// provider set when it starts.
type Live struct {
	// current is the provider's authenticator, or nil without a provider.
	current atomic.Pointer[Authenticator]
}

// ErrNoProvider reports a sign-in or token while no identity provider is set.
var ErrNoProvider = errors.New("auth: no identity provider is set")

// NewLive returns a live authenticator without a provider.
//
// Returns:
//   - *Live: the authenticator.
func NewLive() *Live {
	return &Live{current: atomic.Pointer[Authenticator]{}}
}

// Bearer verifies a command-line client's access token with the provider set
// now.
//
// Parameters:
//   - ctx: carries values.
//   - raw: the token.
//
// Returns:
//   - Identity: the token's identity.
//   - error: [ErrNoProvider], or an error from [Authenticator.Bearer].
func (l *Live) Bearer(ctx context.Context, raw string) (Identity, error) {
	current := l.current.Load()
	if current == nil {
		return Identity{}, ErrNoProvider
	}

	return current.Bearer(ctx, raw)
}

// Begin starts a browser sign-in with the provider set now.
//
// Parameters:
//   - ctx: carries values.
//
// Returns:
//   - Login: the sign-in.
//   - error: [ErrNoProvider], or an error from [Authenticator.Begin].
func (l *Live) Begin(ctx context.Context) (Login, error) {
	current := l.current.Load()
	if current == nil {
		return Login{}, ErrNoProvider
	}

	return current.Begin(ctx)
}

// CLIClients returns the provider's command-line clients.
//
// Returns:
//   - []Client: the clients, or none without a provider.
func (l *Live) CLIClients() []Client {
	current := l.current.Load()
	if current == nil {
		return nil
	}

	return current.CLIClients()
}

// Enabled reports whether an identity provider is set.
//
// Returns:
//   - bool: true with a provider.
func (l *Live) Enabled() bool {
	return l.current.Load() != nil
}

// Finish completes a browser sign-in with the provider set now. A sign-in
// that began with another provider fails.
//
// Parameters:
//   - ctx: carries values.
//   - login: the sign-in Begin started.
//   - state: the callback's state parameter.
//   - code: the callback's authorization code.
//
// Returns:
//   - Identity: the user's identity.
//   - error: [ErrNoProvider], or an error from [Authenticator.Finish].
func (l *Live) Finish(ctx context.Context, login Login, state, code string) (Identity, error) {
	current := l.current.Load()
	if current == nil {
		return Identity{}, ErrNoProvider
	}

	return current.Finish(ctx, login, state, code)
}

// Issuer returns the web client's issuer.
//
// Returns:
//   - string: the issuer, or "" without a provider.
func (l *Live) Issuer() string {
	current := l.current.Load()
	if current == nil {
		return ""
	}

	return current.cfg.Web.Issuer
}

// Name names the provider on the sign-in page.
//
// Returns:
//   - string: the name, or "" for a generic name or without a provider.
func (l *Live) Name() string {
	current := l.current.Load()
	if current == nil {
		return ""
	}

	return current.Name()
}

// Set makes a provider the one sign-in uses. A sign-in or token check
// already running finishes with the provider it started with.
//
// Parameters:
//   - cfg: the provider, or nil to remove it.
func (l *Live) Set(cfg *Config) {
	if cfg == nil {
		l.current.Store(nil)

		return
	}

	l.current.Store(New(*cfg))
}
