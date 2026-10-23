// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package login

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/web/authn"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// Session is who signed in to which gpsu server.
type Session struct {
	// Server is the gpsu server's base URL.
	Server string

	// Name is the user's name.
	Name string

	// Role is the user's role.
	Role auth.Role
}

// Loginer signs the command line in and out. [Service] implements it. The
// login and logout commands take it. They can then be tested with a fake.
type Loginer interface {
	// Login signs in to a gpsu server and keeps the sign-in.
	//
	// Parameters:
	//   - ctx: cancellation such as the user giving up.
	//   - server: the gpsu server.
	//   - prompt: where to tell the user what to open and enter.
	//
	// Returns:
	//   - Session: who signed in.
	//   - error: a server without command-line sign-in, a provider without
	//     device sign-in, a sign-in the user did not approve, or a failure to
	//     keep it.
	Login(ctx context.Context, server *url.URL, prompt io.Writer) (Session, error)

	// Logout forgets the sign-in.
	//
	// Returns:
	//   - string: the server signed out of, or "" when none was signed in.
	//   - error: a sign-in that cannot be forgotten.
	Logout() (string, error)
}

// Service signs in through a provider's device flow.
type Service struct {
	// store keeps the sign-in.
	store *credentials.Store

	// http sends every request.
	http *http.Client
}

// timeout bounds each request but the wait for the user.
const timeout = 30 * time.Second

// scopes are the scopes asked for. offline_access asks for a refresh token.
var scopes = []string{oidc.ScopeOpenID, "profile", "email", oidc.ScopeOfflineAccess}

// Errors of a sign-in.
var (
	// ErrNoSignIn reports a gpsu server without command-line sign-in.
	ErrNoSignIn = errors.New(
		"login: this gpsu has no command-line client configured, so use a personal API token in GPSU_TOKEN",
	)

	// ErrNoDeviceFlow reports a provider without device sign-in.
	ErrNoDeviceFlow = errors.New("login: the identity provider does not offer device sign-in")
)

var _ Loginer = (*Service)(nil)

// New returns a service.
//
// Parameters:
//   - store: keeps the sign-in.
//   - httpClient: sends every request, or nil for one with a 30-second
//     timeout on each request. The wait for the user is many requests.
//
// Returns:
//   - *Service: the service.
func New(store *credentials.Store, httpClient *http.Client) *Service {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: timeout}
	}

	return &Service{store: store, http: httpClient}
}

// Login signs in to a gpsu server and keeps the sign-in. The gpsu server
// names the client. The tokens are checked against it before they are kept.
//
// Parameters:
//   - ctx: cancellation such as the user giving up.
//   - server: the gpsu server.
//   - prompt: where to tell the user what to open and enter.
//
// Returns:
//   - Session: who signed in.
//   - error: [ErrNoSignIn], [ErrNoDeviceFlow], a sign-in the user did not
//     approve, or a failure to keep it.
func (s *Service) Login(ctx context.Context, server *url.URL, prompt io.Writer) (Session, error) {
	target, err := s.client(ctx, server)
	if err != nil {
		return Session{}, err
	}

	ctx = context.WithValue(oidc.ClientContext(ctx, s.http), oauth2.HTTPClient, s.http)

	provider, err := oidc.NewProvider(ctx, target.Issuer)
	if err != nil {
		return Session{}, fmt.Errorf("login: reach the identity provider: %w", err)
	}

	cfg := oauth2.Config{
		ClientID: target.ClientID, ClientSecret: "", Endpoint: provider.Endpoint(), RedirectURL: "", Scopes: scopes,
	}
	if cfg.Endpoint.DeviceAuthURL == "" {
		return Session{}, ErrNoDeviceFlow
	}

	token, err := s.approve(ctx, &cfg, prompt)
	if err != nil {
		return Session{}, err
	}

	signedIn := credentials.Credentials{
		Expiry: token.Expiry, Server: server.String(), Issuer: target.Issuer, ClientID: target.ClientID,
		TokenURL: cfg.Endpoint.TokenURL, AccessToken: secret.Secret(token.AccessToken),
		RefreshToken: secret.Secret(token.RefreshToken),
	}

	var me rest.Me

	check := client.New(client.Config{Server: server, Tokens: client.Static(signedIn.AccessToken)}, s.http)

	err = check.Do(ctx, http.MethodGet, "/me", nil, &me)
	if err != nil {
		return Session{}, fmt.Errorf("login: gpsu does not accept the sign-in: %w", err)
	}

	err = s.store.Save(&signedIn)
	if err != nil {
		return Session{}, fmt.Errorf("login: keep the sign-in: %w", err)
	}

	return Session{Server: signedIn.Server, Name: me.User.Name, Role: me.User.Role}, nil
}

// Logout forgets the sign-in. Nothing is sent. The tokens therefore stay
// valid at the provider until they expire.
//
// Returns:
//   - string: the server signed out of, or "" when none was signed in.
//   - error: a sign-in that cannot be forgotten.
func (s *Service) Logout() (string, error) {
	signedIn, err := s.store.Load()
	if errors.Is(err, credentials.ErrSignedOut) {
		return "", nil
	}

	err = s.store.Delete()
	if err != nil {
		return "", fmt.Errorf("logout: %w", err)
	}

	return signedIn.Server, nil
}

// approve starts a device sign-in and tells the user what to open and enter.
// It then waits for them to approve it.
//
// Parameters:
//   - ctx: cancellation. It also carries the HTTP client.
//   - cfg: the client and the provider's endpoints.
//   - prompt: where to tell the user.
//
// Returns:
//   - *oauth2.Token: the tokens.
//   - error: a sign-in that failed, expired, or was denied.
func (s *Service) approve(ctx context.Context, cfg *oauth2.Config, prompt io.Writer) (*oauth2.Token, error) {
	started, err := cfg.DeviceAuth(ctx)
	if err != nil {
		return nil, fmt.Errorf("login: start the sign-in: %w", err)
	}

	err = writePrompt(prompt, started)
	if err != nil {
		return nil, err
	}

	token, err := cfg.DeviceAccessToken(ctx, started)
	if err != nil {
		return nil, fmt.Errorf("login: the sign-in was not approved: %w", err)
	}

	return token, nil
}

// client reads which public client the gpsu server signs the command line
// in through. It takes the first the server names.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the gpsu server.
//
// Returns:
//   - authn.CLIClient: the client.
//   - error: [ErrNoSignIn], or a server that cannot be read.
func (s *Service) client(ctx context.Context, server *url.URL) (authn.CLIClient, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.JoinPath("/auth/cli").String(), http.NoBody)
	if err != nil {
		return authn.CLIClient{}, fmt.Errorf("login: %w", err)
	}

	response, err := s.http.Do(request)
	if err != nil {
		return authn.CLIClient{}, fmt.Errorf("login: %w: %w", client.ErrUnreachable, err)
	}

	defer response.Body.Close()

	var cli authn.CLI

	err = json.NewDecoder(response.Body).Decode(&cli)
	if response.StatusCode != http.StatusOK || err != nil || len(cli.Clients) == 0 {
		return authn.CLIClient{}, ErrNoSignIn
	}

	return cli.Clients[0], nil
}
