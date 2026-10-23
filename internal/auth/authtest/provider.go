// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authtest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/require"
)

// Provider is an OpenID Connect provider for one test.
type Provider struct {
	// server serves the provider.
	server *httptest.Server

	// mux routes the provider's endpoints.
	mux *http.ServeMux

	// key signs tokens.
	key *rsa.PrivateKey

	// grants are the authorization codes not yet exchanged.
	grants map[string]grant

	// devices are the device sign-ins by device code.
	devices map[string]*device

	// refreshes are the claims of each live refresh token.
	refreshes map[string]map[string]any

	// down makes discovery fail.
	down atomic.Bool

	// mu guards grants.
	mu sync.Mutex
}

// grant is an authorization code's sign-in.
type grant struct {
	// claims are the ID token's claims.
	claims map[string]any

	// challenge is the PKCE code challenge.
	challenge string
}

// device is one device sign-in (RFC 8628 §3.2).
type device struct {
	// claims are the access token's claims once approved, or nil.
	claims map[string]any
}

// inProcess sends each request straight to a handler without a socket.
type inProcess struct {
	// handler answers the requests.
	handler http.Handler
}

// Device flow (RFC 8628 §3.5).
const (
	// grantDevice is the device code grant type.
	grantDevice = "urn:ietf:params:oauth:grant-type:device_code"

	// deviceInterval is how many seconds a device waits between polls. It is
	// short. A test against a real socket then waits little.
	deviceInterval = 1

	// deviceLifetime is how long a device code is valid.
	deviceLifetime = 10 * time.Minute
)

// keyID names the signing key.
const keyID = "test"

// keyBits is the signing key's size.
const keyBits = 2048

// tokenLifetime is how long issued tokens are valid.
const tokenLifetime = time.Hour

// New starts a provider. It stops when the test ends.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *Provider: the provider.
func New(t *testing.T) *Provider {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, keyBits)
	require.NoError(t, err)

	provider := &Provider{
		server: nil, mux: http.NewServeMux(), key: key, grants: make(map[string]grant),
		devices: make(map[string]*device), refreshes: make(map[string]map[string]any), down: atomic.Bool{},
		mu: sync.Mutex{},
	}

	provider.mux.HandleFunc("GET /.well-known/openid-configuration", provider.discovery)
	provider.mux.HandleFunc("GET /jwks", provider.keys)
	provider.mux.HandleFunc("POST /token", provider.token)
	provider.mux.HandleFunc("POST /device", provider.device)

	provider.server = httptest.NewServer(provider.mux)
	t.Cleanup(provider.server.Close)

	return provider
}

// ApproveDevices plays the user approving every pending device sign-in.
//
// Parameters:
//   - claims: the access token's claims such as sub, aud, and groups.
func (p *Provider) ApproveDevices(claims map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, pending := range p.devices {
		if pending.claims == nil {
			pending.claims = maps.Clone(claims)
		}
	}
}

// Authorize plays the user approving a sign-in. It reads the authorization
// URL. It then registers a code whose ID token carries the claims and the
// sign-in's nonce.
//
// Parameters:
//   - t: the test.
//   - authURL: the authorization URL the relying party built.
//   - claims: the ID token's claims such as sub, aud, and groups.
//
// Returns:
//   - string: the state to return in the callback.
//   - string: the authorization code.
func (p *Provider) Authorize(
	t *testing.T, authURL string, claims map[string]any,
) (state, code string) { //nolint:nonamedreturns // Same-type returns need names.
	t.Helper()

	parsed, err := url.Parse(authURL)
	require.NoError(t, err)

	query := parsed.Query()
	require.Equal(t, "S256", query.Get("code_challenge_method"))

	withNonce := maps.Clone(claims)

	withNonce["nonce"] = query.Get("nonce")

	code = rand.Text()

	p.mu.Lock()

	p.grants[code] = grant{claims: withNonce, challenge: query.Get("code_challenge")}
	p.mu.Unlock()

	return query.Get("state"), code
}

// Client returns an HTTP client that reaches the provider in-process. A test
// of polling can then run under [testing/synctest]. Every request goes to the
// provider whatever its host.
//
// Returns:
//   - *[http.Client]: the client.
func (p *Provider) Client() *http.Client {
	return &http.Client{Transport: inProcess{handler: p.mux}}
}

// Issuer returns the provider's issuer URL.
//
// Returns:
//   - string: the URL.
func (p *Provider) Issuer() string {
	return p.server.URL
}

// RefreshToken returns a refresh token for claims like the one a sign-in would
// leave. It works once.
//
// Parameters:
//   - claims: the claims of the tokens it gets.
//
// Returns:
//   - string: the refresh token.
func (p *Provider) RefreshToken(claims map[string]any) string {
	refresh := rand.Text()

	p.mu.Lock()

	p.refreshes[refresh] = maps.Clone(claims)
	p.mu.Unlock()

	return refresh
}

// SetDown makes discovery fail or work again.
//
// Parameters:
//   - down: true to fail.
func (p *Provider) SetDown(down bool) {
	p.down.Store(down)
}

// Sign returns a token with the given claims. It adds the issuer, issue time,
// and expiry unless the claims set them.
//
// Parameters:
//   - t: the test.
//   - claims: the claims.
//
// Returns:
//   - string: the signed token.
func (p *Provider) Sign(t *testing.T, claims map[string]any) string {
	t.Helper()

	token := p.signUnchecked(claims)
	require.NotEmpty(t, token)

	return token
}

// codeGrant exchanges an authorization code. It checks the code's PKCE
// verifier.
//
// Parameters:
//   - writer: the response.
//   - request: the parsed token request.
func (p *Provider) codeGrant(writer http.ResponseWriter, request *http.Request) {
	p.mu.Lock()

	granted, ok := p.grants[request.PostForm.Get("code")]
	delete(p.grants, request.PostForm.Get("code"))
	p.mu.Unlock()

	digest := sha256.Sum256([]byte(request.PostForm.Get("code_verifier")))
	if !ok || base64.RawURLEncoding.EncodeToString(digest[:]) != granted.challenge {
		tokenError(writer, "invalid_grant")

		return
	}

	writeJSON(writer, map[string]any{
		"access_token": "opaque", "token_type": "Bearer", "expires_in": int(tokenLifetime.Seconds()),
		"id_token": p.signUnchecked(granted.claims),
	})
}

// device starts a device sign-in (RFC 8628 §3.2).
//
// Parameters:
//   - writer: the response.
//   - request: unused.
func (p *Provider) device(writer http.ResponseWriter, _ *http.Request) {
	code, userCode := rand.Text(), rand.Text()[:8]

	p.mu.Lock()

	p.devices[code] = &device{claims: nil}
	p.mu.Unlock()

	writeJSON(writer, map[string]any{
		"device_code": code, "user_code": userCode, "verification_uri": p.Issuer() + "/activate",
		"verification_uri_complete": p.Issuer() + "/activate?code=" + userCode,
		"expires_in":                int(deviceLifetime.Seconds()), "interval": deviceInterval,
	})
}

// deviceGrant answers a device's poll. It is pending until the user approves.
// It then issues tokens once (RFC 8628 §3.5).
//
// Parameters:
//   - writer: the response.
//   - request: the parsed token request.
func (p *Provider) deviceGrant(writer http.ResponseWriter, request *http.Request) {
	p.mu.Lock()

	pending, ok := p.devices[request.PostForm.Get("device_code")]
	if ok && pending.claims != nil {
		delete(p.devices, request.PostForm.Get("device_code"))
	}

	p.mu.Unlock()

	switch {
	case !ok:
		tokenError(writer, "expired_token")
	case pending.claims == nil:
		tokenError(writer, "authorization_pending")
	default:
		p.issue(writer, pending.claims)
	}
}

// discovery serves the discovery document (OpenID Connect Discovery 1.0 §4).
//
// Parameters:
//   - writer: the response.
//   - request: unused.
func (p *Provider) discovery(writer http.ResponseWriter, _ *http.Request) {
	if p.down.Load() {
		http.Error(writer, "down", http.StatusServiceUnavailable)

		return
	}

	writeJSON(writer, map[string]any{
		"issuer":                                p.Issuer(),
		"authorization_endpoint":                p.Issuer() + "/authorize",
		"token_endpoint":                        p.Issuer() + "/token",
		"device_authorization_endpoint":         p.Issuer() + "/device",
		"jwks_uri":                              p.Issuer() + "/jwks",
		"id_token_signing_alg_values_supported": []string{"RS256"},
	})
}

// issue issues an access token, a refresh token, and an ID token for
// claims. The refresh token works once.
//
// Parameters:
//   - writer: the response.
//   - claims: the tokens' claims.
func (p *Provider) issue(writer http.ResponseWriter, claims map[string]any) {
	refresh := rand.Text()

	p.mu.Lock()

	p.refreshes[refresh] = claims
	p.mu.Unlock()

	writeJSON(writer, map[string]any{
		"access_token": p.signUnchecked(claims), "token_type": "Bearer", "refresh_token": refresh,
		"expires_in": int(tokenLifetime.Seconds()), "id_token": p.signUnchecked(claims),
	})
}

// keys serves the signing key set.
//
// Parameters:
//   - writer: the response.
//   - request: unused.
func (p *Provider) keys(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{
		Key: &p.key.PublicKey, KeyID: keyID, Algorithm: string(jose.RS256), Use: "sig",
		Certificates: nil, CertificatesURL: nil, CertificateThumbprintSHA1: nil, CertificateThumbprintSHA256: nil,
	}}})
}

// refreshGrant exchanges a refresh token for new tokens. The old refresh token
// stops working. A provider that rotates them does the same.
//
// Parameters:
//   - writer: the response.
//   - request: the parsed token request.
func (p *Provider) refreshGrant(writer http.ResponseWriter, request *http.Request) {
	p.mu.Lock()

	claims, ok := p.refreshes[request.PostForm.Get("refresh_token")]
	delete(p.refreshes, request.PostForm.Get("refresh_token"))
	p.mu.Unlock()

	if !ok {
		tokenError(writer, "invalid_grant")

		return
	}

	p.issue(writer, claims)
}

// signUnchecked signs claims as Sign does. It returns "" on failure. The
// relying party then sees an invalid token.
//
// Parameters:
//   - claims: the claims.
//
// Returns:
//   - string: the signed token, or "".
func (p *Provider) signUnchecked(claims map[string]any) string {
	payload := map[string]any{
		"iss": p.Issuer(), "iat": time.Now().Unix(), "exp": time.Now().Add(tokenLifetime).Unix(),
	}
	maps.Copy(payload, claims)

	body, err := json.Marshal(payload)
	if err != nil {
		return ""
	}

	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: p.key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", keyID))
	if err != nil {
		return ""
	}

	signed, err := signer.Sign(body)
	if err != nil {
		return ""
	}

	token, err := signed.CompactSerialize()
	if err != nil {
		return ""
	}

	return token
}

// token answers a token request by its grant type.
//
// Parameters:
//   - writer: the response.
//   - request: the token request.
func (p *Provider) token(writer http.ResponseWriter, request *http.Request) {
	err := request.ParseForm()
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)

		return
	}

	switch request.PostForm.Get("grant_type") {
	case grantDevice:
		p.deviceGrant(writer, request)
	case "refresh_token":
		p.refreshGrant(writer, request)
	default:
		p.codeGrant(writer, request)
	}
}

// RoundTrip sends a request to the handler.
//
// Parameters:
//   - request: the request.
//
// Returns:
//   - *[http.Response]: the handler's response.
//   - error: nil.
func (t inProcess) RoundTrip(request *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	t.handler.ServeHTTP(recorder, request)

	return recorder.Result(), nil
}

// tokenError writes a token endpoint's error (RFC 6749 §5.2).
//
// Parameters:
//   - writer: the response.
//   - code: the error code such as "invalid_grant".
func tokenError(writer http.ResponseWriter, code string) {
	writeStatus(writer, http.StatusBadRequest, map[string]string{"error": code})
}

// writeJSON writes a JSON response.
//
// Parameters:
//   - writer: the response.
//   - value: the body.
func writeJSON(writer http.ResponseWriter, value any) {
	writeStatus(writer, http.StatusOK, value)
}

// writeStatus writes a JSON response with a status. The content type goes
// first. A client reads an error body by it.
//
// Parameters:
//   - writer: the response.
//   - status: the status code.
//   - value: the body.
func writeStatus(writer http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)

		return
	}

	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)

	_, err = writer.Write(body)
	if err != nil {
		return
	}
}
