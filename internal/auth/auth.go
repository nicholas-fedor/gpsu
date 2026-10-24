// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Config configures sign-in.
type Config struct {
	// Name names the provider on the sign-in page, or is "" for a generic
	// name.
	Name string

	// Web is the confidential client browsers sign in through.
	Web Client

	// RedirectURL is the web client's callback on gpsu's public URL.
	RedirectURL string

	// CLI are the public clients whose access tokens are accepted as bearer
	// tokens.
	CLI []Client

	// Roles map groups to the role a user starts with.
	Roles Roles
}

// Client is one OpenID Connect client.
type Client struct {
	// Issuer is the issuer URL exactly as the provider states it.
	Issuer string

	// ID is the client ID.
	ID string

	// Secret is the client secret, or "" for a public client.
	Secret secret.Secret
}

// Roles map groups to the role a user starts with. A user in several mapped
// groups gets the highest of their roles.
type Roles struct {
	// Admins are the groups whose members administer gpsu.
	Admins []string

	// Operators are the groups whose members may also override fans.
	Operators []string

	// Viewers are the groups whose members may only look.
	Viewers []string
}

// Identity is who a sign-in or token proves the user to be. It decides
// nothing about access. The user's record in gpsu decides that.
type Identity struct {
	// IssuedAt is when the token was issued.
	IssuedAt time.Time

	// Expires is when the token expires.
	Expires time.Time

	// Subject is the provider's stable identifier of the user.
	Subject string

	// Issuer is the issuer that vouched for the user.
	Issuer string

	// Name is the user's display name, or "" when the provider gives none.
	Name string

	// Email is the user's email address, or "".
	Email string

	// GroupRole is the role the user's groups map to, or "" for none.
	GroupRole Role

	// LoginKey identifies the provider sign-in the token comes from. It stays
	// the same across the tokens it refreshes into. It is "" when the token
	// names none.
	LoginKey string
}

// Role is what a user may do.
type Role string

// Authenticator signs users in and verifies bearer tokens.
type Authenticator struct {
	// http fetches discovery documents, keys, and tokens.
	http *http.Client

	// now returns the current time.
	now func() time.Time

	// providers are the issuers' providers. Each is discovered on first use.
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

	// SessionID is a hash of the provider's session the token comes from.
	SessionID string `json:"sid"` //nolint:tagliatelle // OpenID Connect Front-Channel Logout 1.0 §3.

	// Groups are the user's groups.
	Groups []string `json:"groups"`

	// AuthTime is when the user authenticated in Unix seconds.
	AuthTime int64 `json:"auth_time"` //nolint:tagliatelle // OpenID Connect Core 1.0 §2.
}

// Roles in order from the least to the most a user may do.
const (
	// RoleViewer may see status and history.
	RoleViewer Role = "viewer"

	// RoleOperator may also override fans.
	RoleOperator Role = "operator"

	// RoleAdmin may also manage users and read the audit log.
	RoleAdmin Role = "admin"
)

// Local accounts. Their subjects share the users' table with the identity
// provider's. A prefix the provider may not use keeps them apart.
const (
	// LocalIssuer is the issuer of every local sign-in.
	LocalIssuer = "local"

	// LocalPrefix starts every local account's subject. A provider's token
	// whose subject starts with it is refused.
	LocalPrefix = "local:"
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

	// errLocalSubject reports a provider's token with a local subject.
	errLocalSubject = errors.New("subject is reserved for local accounts")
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
//   - bool: true when r ranks at or above need. An unknown role allows
//     nothing and is allowed nothing.
func (r Role) Allows(need Role) bool {
	have, needed := r.rank(), need.rank()

	return have > 0 && needed > 0 && have >= needed
}

// Valid reports a known role.
//
// Returns:
//   - bool: true for viewer, operator, or admin.
func (r Role) Valid() bool {
	return r.rank() > 0
}

// rank orders the roles.
//
// Returns:
//   - int: 1 to 3 from viewer to admin, or 0 for an unknown role.
func (r Role) rank() int {
	switch r {
	case RoleViewer:
		return 1
	case RoleOperator:
		return 2 //nolint:mnd // The middle of three ranks.
	case RoleAdmin:
		return 3 //nolint:mnd // The highest of three ranks.
	default:
		return 0
	}
}

// identity builds the identity of a verified token.
//
// Parameters:
//   - token: the verified token.
//   - tokenClaims: its claims.
//
// Returns:
//   - Identity: the user's identity.
//   - error: [ErrUnauthenticated] for a subject that starts with
//     [LocalPrefix]. Such a subject could otherwise sign in as a local
//     account.
func (c *Config) identity(token *oidc.IDToken, tokenClaims *claims) (Identity, error) {
	if strings.HasPrefix(token.Subject, LocalPrefix) {
		return Identity{}, fmt.Errorf("%w: %w", ErrUnauthenticated, errLocalSubject)
	}

	name := strings.TrimSpace(tokenClaims.Name)
	if name == "" {
		name = tokenClaims.PreferredUsername
	}

	return Identity{
		IssuedAt: token.IssuedAt, Expires: token.Expiry, Subject: token.Subject, Issuer: token.Issuer,
		Name: name, Email: tokenClaims.Email, GroupRole: c.roleOf(tokenClaims.Groups),
		LoginKey: tokenClaims.loginKey(),
	}, nil
}

// roleOf maps a user's groups to the highest role they map to.
//
// Parameters:
//   - groups: the user's groups.
//
// Returns:
//   - Role: the role, or "" when no group maps to one.
func (c *Config) roleOf(groups []string) Role {
	inAny := func(mapped []string) bool {
		return slices.ContainsFunc(groups, func(group string) bool { return slices.Contains(mapped, group) })
	}

	switch {
	case inAny(c.Roles.Admins):
		return RoleAdmin
	case inAny(c.Roles.Operators):
		return RoleOperator
	case inAny(c.Roles.Viewers):
		return RoleViewer
	default:
		return ""
	}
}

// loginKey identifies the provider sign-in a token comes from. It is the
// token's session when the token names one. Otherwise it is the
// authentication time. Both stay the same across refreshed tokens.
//
// Returns:
//   - string: the key, or "" when the token names neither.
func (c *claims) loginKey() string {
	switch {
	case c.SessionID != "":
		return "sid:" + c.SessionID
	case c.AuthTime != 0:
		return "auth_time:" + strconv.FormatInt(c.AuthTime, 10)
	default:
		return ""
	}
}
