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

	// key signs tokens.
	key *rsa.PrivateKey

	// grants are the authorization codes not yet exchanged.
	grants map[string]grant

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

// keyID names the signing key.
const keyID = "test"

// keyBits is the signing key's size.
const keyBits = 2048

// tokenLifetime is how long issued tokens are valid.
const tokenLifetime = time.Hour

// New starts a provider, stopped when the test ends.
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

	provider := &Provider{server: nil, key: key, grants: make(map[string]grant), down: atomic.Bool{}, mu: sync.Mutex{}}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", provider.discovery)
	mux.HandleFunc("GET /jwks", provider.keys)
	mux.HandleFunc("POST /token", provider.token)

	provider.server = httptest.NewServer(mux)
	t.Cleanup(provider.server.Close)

	return provider
}

// Authorize plays the user approving a sign-in. It reads the authorization
// URL. It then registers a code whose ID token carries the claims and the
// sign-in's nonce.
//
// Parameters:
//   - t: the test.
//   - authURL: the authorization URL the relying party built.
//   - claims: the ID token's claims, such as sub, aud, and groups.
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

// Issuer returns the provider's issuer URL.
//
// Returns:
//   - string: the URL.
func (p *Provider) Issuer() string {
	return p.server.URL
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

// signUnchecked signs claims as Sign does. It returns "" on failure, so the
// relying party sees an invalid token.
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

// token exchanges an authorization code, checking its PKCE verifier.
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

	p.mu.Lock()

	granted, ok := p.grants[request.PostForm.Get("code")]
	delete(p.grants, request.PostForm.Get("code"))
	p.mu.Unlock()

	digest := sha256.Sum256([]byte(request.PostForm.Get("code_verifier")))
	if !ok || base64.RawURLEncoding.EncodeToString(digest[:]) != granted.challenge {
		writer.WriteHeader(http.StatusBadRequest)
		writeJSON(writer, map[string]string{"error": "invalid_grant"})

		return
	}

	writeJSON(writer, map[string]any{
		"access_token": "opaque", "token_type": "Bearer", "expires_in": int(tokenLifetime.Seconds()),
		"id_token": p.signUnchecked(granted.claims),
	})
}

// writeJSON writes a JSON response.
//
// Parameters:
//   - writer: the response.
//   - value: the body.
func writeJSON(writer http.ResponseWriter, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)

		return
	}

	writer.Header().Set("Content-Type", "application/json")

	_, err = writer.Write(body)
	if err != nil {
		return
	}
}
