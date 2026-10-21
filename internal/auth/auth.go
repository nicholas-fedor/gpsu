// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Config configures sign-in.
type Config struct {
	// Web is the confidential client browsers sign in through.
	Web Client

	// RedirectURL is the web client's callback, on gpsu's public URL.
	RedirectURL string

	// CLI are the public clients whose access tokens are accepted as bearer
	// tokens.
	CLI []Client

	// Roles map groups to roles.
	Roles Roles
}

// Client is one OpenID Connect client.
type Client struct {
	// Issuer is the issuer URL, exactly as the provider states it.
	Issuer string

	// ID is the client ID.
	ID string

	// Secret is the client secret, or "" for a public client.
	Secret secret.Secret
}

// Roles map groups to roles. A user in an admin group is an admin, whatever
// else they are in.
type Roles struct {
	// Admins are the groups whose members administer gpsu.
	Admins []string

	// Viewers are the groups whose members may only look.
	Viewers []string
}

// Principal is a signed-in user.
type Principal struct {
	// Subject is the provider's stable identifier of the user.
	Subject string

	// Name is the user's display name, or "" when the provider gives none.
	Name string

	// Email is the user's email address, or "".
	Email string

	// Role is what the user may do.
	Role Role
}

// Role is what a user may do.
type Role string

// Authenticator signs users in and verifies bearer tokens.
type Authenticator struct {
	// http fetches discovery documents, keys, and tokens.
	http *http.Client

	// now returns the current time.
	now func() time.Time

	// providers are the issuers' providers, discovered on first use.
	providers map[string]*provider

	// cfg is the configuration.
	cfg Config

	// mu guards providers.
	mu sync.Mutex
}

// claims are the ID and access token claims gpsu reads.
type claims struct {
	// Name is the user's full name.
	Name string `json:"name"`

	// PreferredUsername is the user's short name.
	PreferredUsername string `json:"preferred_username"` //nolint:tagliatelle // OpenID Connect Core 1.0 §5.1.

	// Email is the user's email address.
	Email string `json:"email"`

	// AuthorizedParty is the client the token was issued to.
	AuthorizedParty string `json:"azp"` //nolint:tagliatelle // OpenID Connect Core 1.0 §2.

	// Groups are the user's groups.
	Groups []string `json:"groups"`
}

// Roles.
const (
	// RoleViewer may see status and history.
	RoleViewer Role = "viewer"

	// RoleAdmin may also change modes, overrides, and curves.
	RoleAdmin Role = "admin"
)

// Timeouts and intervals of requests to the identity provider.
const (
	// requestTimeout bounds one request to the provider.
	requestTimeout = 10 * time.Second

	// retryAfter is the least time between discovery attempts of an issuer.
	retryAfter = 10 * time.Second
)

// Errors.
var (
	// ErrUnavailable reports an identity provider that could not be reached.
	ErrUnavailable = errors.New("auth: identity provider unavailable")

	// ErrUnauthenticated reports a sign-in or token that did not verify.
	ErrUnauthenticated = errors.New("auth: not authenticated")

	// ErrNoRole reports a user in no mapped group.
	ErrNoRole = errors.New("auth: no role for this user")
)

// New returns an authenticator. It contacts no provider until it is used.
//
// Parameters:
//   - cfg: the clients and roles.
//
// Returns:
//   - *Authenticator: the authenticator.
func New(cfg Config) *Authenticator {
	return &Authenticator{
		http:      &http.Client{Timeout: requestTimeout}, //nolint:exhaustruct // The defaults suit the rest.
		now:       time.Now,
		providers: make(map[string]*provider),
		cfg:       cfg,
		mu:        sync.Mutex{},
	}
}

// Allows reports whether a role may do what another role may.
//
// Parameters:
//   - need: the role required.
//
// Returns:
//   - bool: true when r is need or above it.
func (r Role) Allows(need Role) bool {
	switch r {
	case RoleAdmin:
		return true
	case RoleViewer:
		return need == RoleViewer
	default:
		return false
	}
}

// principal builds the principal of verified claims.
//
// Parameters:
//   - subject: the token's subject.
//   - token: the token's claims.
//
// Returns:
//   - Principal: the user.
//   - error: [ErrNoRole] for a user in no mapped group.
func (c *Config) principal(subject string, token *claims) (Principal, error) {
	role, err := c.roleOf(token.Groups)
	if err != nil {
		return Principal{}, err
	}

	name := strings.TrimSpace(token.Name)
	if name == "" {
		name = token.PreferredUsername
	}

	return Principal{Subject: subject, Name: name, Email: token.Email, Role: role}, nil
}

// roleOf maps a user's groups to a role.
//
// Parameters:
//   - groups: the user's groups.
//
// Returns:
//   - Role: the role.
//   - error: [ErrNoRole] for a user in no mapped group.
func (c *Config) roleOf(groups []string) (Role, error) {
	inAny := func(mapped []string) bool {
		return slices.ContainsFunc(groups, func(group string) bool { return slices.Contains(mapped, group) })
	}

	switch {
	case inAny(c.Roles.Admins):
		return RoleAdmin, nil
	case inAny(c.Roles.Viewers):
		return RoleViewer, nil
	default:
		return "", ErrNoRole
	}
}
