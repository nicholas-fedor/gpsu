// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package vault

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Config says how to reach Vault and log in.
type Config struct {
	// Auth says how to log in.
	Auth Auth

	// Address is Vault's URL such as "https://vault.example:8200".
	Address string

	// Namespace is the namespace to work in, or "" for the root.
	Namespace string

	// ServerName overrides the name the TLS certificate must show, or ""
	// for the address's host.
	ServerName string

	// CA is the PEM-encoded CA Vault's certificate must chain to. Empty
	// trusts the system's roots.
	CA []byte

	// Timeout bounds each request. Zero means [DefaultTimeout].
	Timeout time.Duration

	// AllowHTTP permits an http:// address such as a Vault Agent listener
	// on the loopback address.
	AllowHTTP bool
}

// Auth says how the client logs in.
type Auth struct {
	// Read reads the files below.
	Read func(name string) ([]byte, error)

	// Method is the auth method.
	Method Method

	// Mount is where the auth method is mounted. Empty means the method's
	// name.
	Mount string

	// Role is the role to log in as. Kubernetes and JWT auth need it.
	Role string

	// TokenFile holds a JWT for Kubernetes and JWT auth. For token auth it
	// holds a Vault token. It is read at each login. A rotated one is
	// therefore used.
	TokenFile string

	// RoleID is AppRole's role ID.
	RoleID string

	// SecretIDFile holds AppRole's secret ID.
	SecretIDFile string
}

// Method is a Vault auth method.
type Method string

// setting is one setting an auth method needs.
type setting struct {
	// name describes it in an error.
	name string

	// value is its value, or "" when it is missing.
	value string
}

// Ref names one key of a KV version 2 secret.
type Ref struct {
	// Mount is where the KV engine is mounted such as "secret".
	Mount string

	// Path is the secret's path within the mount.
	Path string

	// Key is the key within the secret.
	Key string
}

// Client reads secrets from Vault. It is safe for concurrent use.
type Client struct {
	// expires is when the token should be replaced, or the zero time for
	// never.
	expires time.Time

	// http sends the requests.
	http *http.Client

	// base is Vault's address.
	base *url.URL

	// token is the current token, or "" before the first login.
	token secret.Secret

	// cfg is the configuration.
	cfg Config

	// mu guards the token and its expiry. It is never held across a
	// request.
	mu sync.Mutex
}

// Auth methods.
const (
	// MethodKubernetes logs in with the pod's service account token.
	MethodKubernetes Method = "kubernetes"

	// MethodJWT logs in with a JWT such as a projected service account
	// token checked against the cluster's keys.
	MethodJWT Method = "jwt"

	// MethodAppRole logs in with a role ID and a secret ID.
	MethodAppRole Method = "approle"

	// MethodToken uses a Vault token from a file such as one Vault Agent
	// keeps fresh.
	MethodToken Method = "token"
)

// Request limits.
const (
	// DefaultTimeout bounds each request.
	DefaultTimeout = 5 * time.Second

	// maxBody bounds a response body.
	maxBody = 1 << 20

	// leaseShare is the share of a token's lease after which it is replaced.
	leaseShare = 2

	// leaseParts divides a lease into parts. The token is replaced once
	// leaseShare of them pass.
	leaseParts = 3
)

// Errors a request can return.
var (
	// ErrForbidden reports a request Vault refused even after a fresh login.
	ErrForbidden = errors.New("vault: permission denied")

	// ErrNotFound reports a secret or version that does not exist.
	ErrNotFound = errors.New("vault: secret not found")

	// ErrSealed reports a Vault that is sealed or cannot serve.
	ErrSealed = errors.New("vault: sealed or unavailable")

	// ErrConfig reports a configuration the client cannot use.
	ErrConfig = errors.New("vault: invalid configuration")

	// ErrResponse reports an answer the client did not expect.
	ErrResponse = errors.New("vault: unexpected response")
)

// New returns a client. It contacts Vault only when it first reads a
// secret.
//
// Parameters:
//   - cfg: how to reach Vault and log in.
//
// Returns:
//   - *Client: the client.
//   - error: [ErrConfig] for an address, CA, or auth method it cannot use.
func New(cfg Config) (*Client, error) {
	base, err := cfg.base()
	if err != nil {
		return nil, err
	}

	err = cfg.Auth.check()
	if err != nil {
		return nil, err
	}

	transport, err := transportFor(cfg)
	if err != nil {
		return nil, err
	}

	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}

	return &Client{
		expires: time.Time{}, http: &http.Client{Transport: transport, CheckRedirect: noRedirects},
		base: base, token: "", cfg: cfg, mu: sync.Mutex{},
	}, nil
}

// Close revokes the client's token when it logged in for one. A token from a
// file belongs to whoever wrote it. Close leaves it alone.
//
// Parameters:
//   - ctx: cancellation for the request.
//
// Returns:
//   - error: a failure to revoke.
func (c *Client) Close(ctx context.Context) error {
	c.mu.Lock()

	issued := c.token

	c.token = ""
	c.mu.Unlock()

	if issued == "" || c.cfg.Auth.Method == MethodToken {
		return nil
	}

	_, err := c.do(ctx, http.MethodPost, "auth/token/revoke-self", issued, nil)

	return err
}

// Read returns one key of a secret's latest version.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - ref: the secret and key.
//
// Returns:
//   - secret.Secret: the value.
//   - int: the version read.
//   - error: [ErrForbidden], [ErrNotFound], [ErrSealed], [ErrResponse], or a
//     failure to reach Vault or log in.
func (c *Client) Read(ctx context.Context, ref Ref) (secret.Secret, int, error) {
	path, err := ref.dataPath()
	if err != nil {
		return "", 0, err
	}

	body, err := c.authorized(ctx, http.MethodGet, path)
	if err != nil {
		return "", 0, fmt.Errorf("read %s/%s: %w", ref.Mount, ref.Path, err)
	}

	value, version, err := decodeKV(body, ref.Key)
	if err != nil {
		return "", 0, fmt.Errorf("%w: %s/%s: %w", ErrResponse, ref.Mount, ref.Path, err)
	}

	return value, version, nil
}

// Secret returns a source that reads one key at each use.
//
// Parameters:
//   - ref: the secret and key.
//
// Returns:
//   - Secret: the source.
func (c *Client) Secret(ref Ref) Secret {
	return Secret{client: c, ref: ref}
}

// authorized sends a request with a token. A refused token may only have
// expired or been revoked. It gets one fresh login and one retry.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - method: the HTTP method.
//   - path: the path under /v1/.
//
// Returns:
//   - []byte: the response body.
//   - error: the request's failure.
func (c *Client) authorized(ctx context.Context, method, path string) ([]byte, error) {
	token, err := c.currentToken(ctx)
	if err != nil {
		return nil, err
	}

	body, err := c.do(ctx, method, path, token, nil)
	if !errors.Is(err, ErrForbidden) {
		return body, err
	}

	c.forget(token)

	token, err = c.currentToken(ctx)
	if err != nil {
		return nil, err
	}

	return c.do(ctx, method, path, token, nil)
}

// currentToken returns a good token. It logs in for a new one when needed.
// A token from a file is read again each time. The file's writer can
// therefore replace it. The lock guards only the token itself and never a
// request. A caller's deadline therefore bounds every wait.
//
// Parameters:
//   - ctx: cancellation and deadline.
//
// Returns:
//   - secret.Secret: the token.
//   - error: a failure to log in.
func (c *Client) currentToken(ctx context.Context) (secret.Secret, error) {
	if c.cfg.Auth.Method == MethodToken {
		return c.cfg.Auth.readFile(ctx, c.cfg.Auth.TokenFile)
	}

	c.mu.Lock()

	current, expires := c.token, c.expires
	c.mu.Unlock()

	if current != "" && (expires.IsZero() || time.Now().Before(expires)) {
		return current, nil
	}

	issued, err := c.login(ctx)
	if err != nil {
		return "", err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.token, c.expires = issued.value, time.Time{}

	if issued.lease > 0 {
		c.expires = time.Now().Add(issued.lease * leaseShare / leaseParts)
	}

	return issued.value, nil
}

// do sends one request and checks its status.
//
// Parameters:
//   - ctx: cancellation and deadline. The request also gets the client's
//     timeout.
//   - method: the HTTP method.
//   - path: the path under /v1/.
//   - token: the token to send, or "" for none.
//   - payload: the JSON body, or nil for none.
//
// Returns:
//   - []byte: the response body.
//   - error: [ErrForbidden], [ErrNotFound], [ErrSealed], [ErrResponse], or a
//     transport failure.
func (c *Client) do(ctx context.Context, method, path string, token secret.Secret, payload any) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()

	var body io.Reader = http.NoBody

	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}

		body = bytes.NewReader(encoded)
	}

	request, err := http.NewRequestWithContext(ctx, method, c.base.String()+"/v1/"+path, body)
	if err != nil {
		return nil, fmt.Errorf("vault: %w", err)
	}

	c.headers(request, token)

	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("vault: %w", err)
	}

	defer response.Body.Close()

	read, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("vault: read response: %w", err)
	}

	return read, statusError(response.StatusCode, read)
}

// forget drops a token Vault refused. It does nothing when another request
// already replaced it.
//
// Parameters:
//   - refused: the token.
func (c *Client) forget(refused secret.Secret) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.token == refused {
		c.token = ""
	}
}

// headers sets the headers every request carries.
//
// Parameters:
//   - request: the request.
//   - token: the token, or "" for none.
func (c *Client) headers(request *http.Request, token secret.Secret) {
	request.Header.Set("X-Vault-Request", "true")
	request.Header.Set("Content-Type", "application/json")

	if token != "" {
		request.Header.Set("X-Vault-Token", token.Reveal())
	}

	if c.cfg.Namespace != "" {
		request.Header.Set("X-Vault-Namespace", c.cfg.Namespace)
	}
}

// login logs in with the configured auth method.
//
// Parameters:
//   - ctx: cancellation and deadline.
//
// Returns:
//   - token: the new token.
//   - error: a credential file that cannot be read, or a failed login.
func (c *Client) login(ctx context.Context) (token, error) {
	payload, err := c.cfg.Auth.payload(ctx)
	if err != nil {
		return token{}, err
	}

	body, err := c.do(ctx, http.MethodPost, "auth/"+c.cfg.Auth.mount()+"/login", "", payload)
	if err != nil {
		return token{}, fmt.Errorf("log in with %s auth: %w", c.cfg.Auth.Method, err)
	}

	issued, err := decodeLogin(body)
	if err != nil {
		return token{}, fmt.Errorf("%w: log in with %s auth: %w", ErrResponse, c.cfg.Auth.Method, err)
	}

	return issued, nil
}

// Validate checks a configuration without contacting Vault.
//
// Returns:
//   - error: [ErrConfig] for an address, CA, or auth method the client
//     cannot use.
func (c Config) Validate() error {
	_, err := c.base()
	if err == nil {
		err = c.Auth.check()
	}

	if err == nil {
		_, err = transportFor(c)
	}

	return err
}

// base parses Vault's address.
//
// Returns:
//   - *[url.URL]: the address.
//   - error: [ErrConfig] for an address that does not parse, or one that
//     uses http without [Config.AllowHTTP].
func (c Config) base() (*url.URL, error) {
	base, err := url.Parse(strings.TrimRight(c.Address, "/"))
	if err != nil || base.Host == "" {
		return nil, fmt.Errorf("%w: address %q", ErrConfig, c.Address)
	}

	switch {
	case base.Scheme == "https":
	case base.Scheme == "http" && c.AllowHTTP:
	default:
		return nil, fmt.Errorf("%w: address %q must use https", ErrConfig, c.Address)
	}

	return base, nil
}

// check validates the auth settings that need no file.
//
// Returns:
//   - error: [ErrConfig] for an unknown method or a missing setting.
func (a Auth) check() error {
	if a.Read == nil {
		return fmt.Errorf("%w: no way to read files", ErrConfig)
	}

	var required []setting

	switch a.Method {
	case MethodKubernetes, MethodJWT:
		required = []setting{{name: "a role", value: a.Role}, {name: "a token file", value: a.TokenFile}}
	case MethodAppRole:
		required = []setting{{name: "a role ID", value: a.RoleID}, {name: "a secret ID file", value: a.SecretIDFile}}
	case MethodToken:
		required = []setting{{name: "a token file", value: a.TokenFile}}
	default:
		return fmt.Errorf("%w: unknown auth method %q", ErrConfig, a.Method)
	}

	for _, needed := range required {
		if needed.value == "" {
			return fmt.Errorf("%w: %s auth needs %s", ErrConfig, a.Method, needed.name)
		}
	}

	return nil
}

// mount returns where the auth method is mounted.
//
// Returns:
//   - string: the mount.
func (a Auth) mount() string {
	if a.Mount != "" {
		return strings.Trim(a.Mount, "/")
	}

	return string(a.Method)
}

// payload returns the login request's body. It reads the credential's file.
//
// Parameters:
//   - ctx: cancellation for reading the file.
//
// Returns:
//   - map[string]string: the body.
//   - error: a file that cannot be read or is empty.
func (a Auth) payload(ctx context.Context) (map[string]string, error) {
	if a.Method == MethodAppRole {
		secretID, err := a.readFile(ctx, a.SecretIDFile)
		if err != nil {
			return nil, err
		}

		return map[string]string{"role_id": a.RoleID, "secret_id": secretID.Reveal()}, nil
	}

	jwt, err := a.readFile(ctx, a.TokenFile)
	if err != nil {
		return nil, err
	}

	return map[string]string{"role": a.Role, "jwt": jwt.Reveal()}, nil
}

// readFile reads a credential from a file.
//
// Parameters:
//   - ctx: cancellation for reading the file.
//   - name: the file.
//
// Returns:
//   - secret.Secret: the credential without surrounding space.
//   - error: a file that cannot be read or is empty.
func (a Auth) readFile(ctx context.Context, name string) (secret.Secret, error) {
	value, err := secret.File{Read: a.Read, Path: name}.Resolve(ctx)
	if err != nil {
		return "", fmt.Errorf("vault: %w", err)
	}

	return secret.Secret(strings.TrimSpace(value.Reveal())), nil
}

// Validate checks a reference without contacting Vault.
//
// Returns:
//   - error: [ErrConfig] for a missing key, or an empty or unsafe path.
func (r Ref) Validate() error {
	_, err := r.dataPath()

	return err
}

// dataPath returns the path of a KV version 2 read.
//
// Returns:
//   - string: the path under /v1/.
//   - error: [ErrConfig] for an empty or unsafe segment.
func (r Ref) dataPath() (string, error) {
	if r.Key == "" {
		return "", fmt.Errorf("%w: no key", ErrConfig)
	}

	mount, err := escapeSegments(r.Mount)
	if err != nil {
		return "", err
	}

	path, err := escapeSegments(r.Path)
	if err != nil {
		return "", err
	}

	return mount + "/data/" + path, nil
}

// escapeSegments escapes each segment of a slash-separated path.
//
// Parameters:
//   - path: the path.
//
// Returns:
//   - string: the escaped path.
//   - error: [ErrConfig] for an empty path, an empty segment, or a "." or
//     ".." segment.
func escapeSegments(path string) (string, error) {
	segments := strings.Split(strings.Trim(path, "/"), "/")

	for i, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return "", fmt.Errorf("%w: path %q", ErrConfig, path)
		}

		segments[i] = url.PathEscape(segment)
	}

	return strings.Join(segments, "/"), nil
}

// noRedirects refuses redirects. A token then never follows one elsewhere.
//
// Parameters:
//   - request: the redirected request.
//   - via: the requests before it.
//
// Returns:
//   - error: always [http.ErrUseLastResponse].
func noRedirects(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// statusError maps a response status to an error.
//
// Parameters:
//   - status: the status code.
//   - body: the response body that holds Vault's messages.
//
// Returns:
//   - error: the matching error, or nil for success.
func statusError(status int, body []byte) error {
	if status >= http.StatusOK && status < http.StatusMultipleChoices {
		return nil
	}

	detail := decodeErrors(body)
	if detail == "" {
		detail = strconv.Itoa(status) + " " + http.StatusText(status)
	}

	switch {
	case status == http.StatusForbidden:
		return fmt.Errorf("%w: %s", ErrForbidden, detail)
	case status == http.StatusNotFound:
		return fmt.Errorf("%w: %s", ErrNotFound, detail)
	case status == http.StatusTooManyRequests || status >= http.StatusInternalServerError:
		return fmt.Errorf("%w: %s", ErrSealed, detail)
	default:
		return fmt.Errorf("%w: %s", ErrResponse, detail)
	}
}

// transportFor returns the HTTP transport. It trusts only the configured CA
// when one is set.
//
// Parameters:
//   - cfg: the configuration.
//
// Returns:
//   - *[http.Transport]: the transport.
//   - error: [ErrConfig] for a CA that holds no certificate.
func transportFor(cfg Config) (*http.Transport, error) {
	//nolint:exhaustruct_v5 // The rest keep their defaults.
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: cfg.ServerName}

	if len(cfg.CA) > 0 {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(cfg.CA) {
			return nil, fmt.Errorf("%w: the CA holds no certificate", ErrConfig)
		}

		tlsConfig.RootCAs = pool
	}

	defaults, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, fmt.Errorf("%w: the default transport is not an *http.Transport", ErrConfig)
	}

	transport := defaults.Clone()

	transport.TLSClientConfig = tlsConfig
	transport.Proxy = nil

	return transport, nil
}
