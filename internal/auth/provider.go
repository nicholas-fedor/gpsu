// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// provider is one issuer's provider. It is discovered on first use.
type provider struct {
	// triedAt is when discovery last failed.
	triedAt time.Time

	// err is the last discovery failure.
	err error

	// oidc is the discovered provider, or nil before discovery succeeds.
	oidc *oidc.Provider

	// mu serializes discovery.
	mu sync.Mutex
}

// provider returns an issuer's provider. It discovers the provider on first
// use. While discovery fails, it tries again at most once per retryAfter.
//
// Parameters:
//   - ctx: carries values only. Discovery has its own deadline.
//   - issuer: the issuer URL.
//
// Returns:
//   - *oidc.Provider: the provider.
//   - error: [ErrUnavailable] while discovery fails.
func (a *Authenticator) provider(ctx context.Context, issuer string) (*oidc.Provider, error) {
	a.mu.Lock()

	entry, ok := a.providers[issuer]
	if !ok {
		entry = &provider{triedAt: time.Time{}, err: nil, oidc: nil, mu: sync.Mutex{}}
		a.providers[issuer] = entry
	}

	a.mu.Unlock()

	entry.mu.Lock()
	defer entry.mu.Unlock()

	if entry.oidc != nil {
		return entry.oidc, nil
	}

	if !entry.triedAt.IsZero() && a.now().Sub(entry.triedAt) < retryAfter {
		return nil, fmt.Errorf("%w: %s: %w", ErrUnavailable, issuer, entry.err)
	}

	discoveryCtx, cancel := a.requestContext(ctx)
	defer cancel()

	discovered, err := oidc.NewProvider(discoveryCtx, issuer)
	if err != nil {
		entry.triedAt, entry.err = a.now(), err

		return nil, fmt.Errorf("%w: %s: %w", ErrUnavailable, issuer, err)
	}

	entry.oidc = discovered

	return discovered, nil
}

// requestContext returns a context for requests to the provider. It keeps
// ctx's values and carries the authenticator's HTTP client. It also has a
// deadline of its own.
//
// Parameters:
//   - ctx: the context whose values are kept.
//
// Returns:
//   - [context.Context]: the request context.
//   - [context.CancelFunc]: releases it.
func (a *Authenticator) requestContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(oidc.ClientContext(context.WithoutCancel(ctx), a.http), requestTimeout)
}
