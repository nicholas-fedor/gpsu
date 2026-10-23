// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package credentials

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Source gives a signed-in user's access token. It refreshes the token
// before it expires and saves each refresh.
type Source struct {
	// store keeps each refresh.
	store *Store

	// http sends the refreshes.
	http *http.Client

	// now returns the current time.
	now func() time.Time

	// credentials are the sign-in.
	credentials Credentials

	// mu guards credentials.
	mu sync.Mutex
}

// Refreshing.
const (
	// early is how long before its expiry a token is refreshed. The token
	// then stays valid while the request travels.
	early = 30 * time.Second

	// refreshTimeout bounds a refresh.
	refreshTimeout = 30 * time.Second
)

// ErrExpired reports a sign-in whose tokens no longer work.
var ErrExpired = errors.New("credentials: the sign-in ended, so sign in again with gpsu login")

var _ client.TokenSource = (*Source)(nil)

// NewSource returns a source of a sign-in's access tokens.
//
// Parameters:
//   - store: keeps each refresh.
//   - credentials: the sign-in.
//   - httpClient: sends the refreshes, or nil for one with a 30-second
//     timeout.
//
// Returns:
//   - *Source: the source.
func NewSource(store *Store, credentials *Credentials, httpClient *http.Client) *Source {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: refreshTimeout}
	}

	return &Source{store: store, http: httpClient, now: time.Now, credentials: *credentials, mu: sync.Mutex{}}
}

// Token returns an access token that is valid now. One close to its expiry
// is refreshed first. The refresh is saved.
//
// Parameters:
//   - ctx: cancellation of the refresh.
//
// Returns:
//   - secret.Secret: the token.
//   - error: [ErrExpired] for a sign-in that cannot be refreshed, or a
//     failed refresh or save.
func (s *Source) Token(ctx context.Context) (secret.Secret, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.now().Add(early).Before(s.credentials.Expiry) {
		return s.credentials.AccessToken, nil
	}

	if s.credentials.RefreshToken == "" {
		return "", ErrExpired
	}

	refreshed, err := s.refresh(ctx)
	if err != nil {
		return "", err
	}

	s.credentials.AccessToken = secret.Secret(refreshed.AccessToken)
	s.credentials.Expiry = refreshed.Expiry

	if refreshed.RefreshToken != "" {
		s.credentials.RefreshToken = secret.Secret(refreshed.RefreshToken)
	}

	err = s.store.Save(&s.credentials)
	if err != nil {
		return "", err
	}

	return s.credentials.AccessToken, nil
}

// refresh trades the refresh token for new tokens.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - *oauth2.Token: the new tokens.
//   - error: [ErrExpired] for a refresh token the provider refuses, or a
//     failed request.
func (s *Source) refresh(ctx context.Context) (*oauth2.Token, error) {
	cfg := oauth2.Config{
		ClientID: s.credentials.ClientID, ClientSecret: "", RedirectURL: "", Scopes: nil,
		Endpoint: oauth2.Endpoint{
			AuthURL: "", DeviceAuthURL: "", TokenURL: s.credentials.TokenURL, AuthStyle: oauth2.AuthStyleInParams,
		},
	}

	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.http)

	expired := &oauth2.Token{RefreshToken: s.credentials.RefreshToken.Reveal()}

	refreshed, err := cfg.TokenSource(ctx, expired).Token()

	var refused *oauth2.RetrieveError

	if errors.As(err, &refused) && refused.ErrorCode == "invalid_grant" {
		return nil, fmt.Errorf("%w: %w", ErrExpired, err)
	}

	if err != nil {
		return nil, fmt.Errorf("credentials: refresh: %w", err)
	}

	return refreshed, nil
}
