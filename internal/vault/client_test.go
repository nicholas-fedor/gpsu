// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package vault

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io/fs"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// fakeVault serves the parts of Vault's API the client uses. It issues
// numbered tokens and keeps one KV version 2 secret.
type fakeVault struct {
	// valid are the tokens it accepts.
	valid map[string]bool

	// logins are the bodies of the logins it accepted. The oldest comes first.
	logins []map[string]string

	// revoked are the tokens revoked through revoke-self.
	revoked []string

	// headers are the last read's headers.
	headers http.Header

	// data are the secret's keys and values.
	data map[string]any

	// status is the status that answers every read when it is set.
	status int

	// lease is each token's lease in seconds.
	lease int

	// mu guards the fields above.
	mu sync.Mutex
}

// testRef is the secret the fake keeps.
var testRef = Ref{Mount: "secret", Path: "gpsu/r730xd", Key: "password"}

// ServeHTTP answers one request.
//
// Parameters:
//   - writer: the response.
//   - request: the request.
func (f *fakeVault) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if request.Header.Get("X-Vault-Request") != "true" {
		writer.WriteHeader(http.StatusPreconditionFailed)

		return
	}

	switch request.URL.Path {
	case "/v1/auth/kubernetes/login", "/v1/auth/approle/login":
		f.login(writer, request)
	case "/v1/auth/token/revoke-self":
		f.revoked = append(f.revoked, request.Header.Get("X-Vault-Token"))
		delete(f.valid, request.Header.Get("X-Vault-Token"))
		writer.WriteHeader(http.StatusNoContent)
	case "/v1/secret/data/gpsu/r730xd":
		f.read(writer, request)
	default:
		writeJSON(writer, http.StatusNotFound, map[string]any{"errors": []string{}})
	}
}

// login issues a token for any login with a body.
//
// Parameters:
//   - writer: the response.
//   - request: the login request.
func (f *fakeVault) login(writer http.ResponseWriter, request *http.Request) {
	var body map[string]string
	if json.NewDecoder(request.Body).Decode(&body) != nil {
		writeJSON(writer, http.StatusBadRequest, map[string]any{"errors": []string{"bad body"}})

		return
	}

	f.logins = append(f.logins, body)
	token := "token-" + string(rune('0'+len(f.logins)))
	f.valid[token] = true

	writeJSON(writer, http.StatusOK, map[string]any{
		"auth": map[string]any{"client_token": token, "lease_duration": f.lease},
	})
}

// read answers a read of the secret that carries a valid token.
//
// Parameters:
//   - writer: the response.
//   - request: the read.
func (f *fakeVault) read(writer http.ResponseWriter, request *http.Request) {
	f.headers = request.Header.Clone()

	switch {
	case f.status != 0:
		writeJSON(writer, f.status, map[string]any{"errors": []string{"Vault is sealed"}})
	case !f.valid[request.Header.Get("X-Vault-Token")]:
		writeJSON(writer, http.StatusForbidden, map[string]any{"errors": []string{"permission denied"}})
	default:
		writeJSON(writer, http.StatusOK, map[string]any{
			"data": map[string]any{"data": f.data, "metadata": map[string]any{"version": 7}},
		})
	}
}

// loginCount returns how many logins the fake accepted.
//
// Returns:
//   - int: the count.
func (f *fakeVault) loginCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.logins)
}

// writeJSON writes a JSON response.
//
// Parameters:
//   - writer: the response.
//   - status: the status code.
//   - body: the body.
func writeJSON(writer http.ResponseWriter, status int, body map[string]any) {
	encoded, err := json.Marshal(body)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)

		return
	}

	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_, _ = writer.Write(encoded)
}

// files returns a reader of fixed files.
//
// Parameters:
//   - contents: each file's contents by name.
//
// Returns:
//   - func(string) ([]byte, error): the reader.
func files(contents map[string]string) func(string) ([]byte, error) {
	return func(name string) ([]byte, error) {
		value, ok := contents[name]
		if !ok {
			return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
		}

		return []byte(value), nil
	}
}

// newFake starts a fake Vault over plain HTTP and a client that logs in to
// it with Kubernetes auth. Both stop when the test ends.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fakeVault: the fake.
//   - *Client: the client.
func newFake(t *testing.T) (*fakeVault, *Client) {
	t.Helper()

	fake := &fakeVault{
		valid: map[string]bool{}, logins: nil, revoked: nil, headers: nil,
		data: map[string]any{"password": "calvin", "port": 623}, status: 0, lease: 3600, mu: sync.Mutex{},
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)

	client, err := New(Config{
		Auth: Auth{
			Read: files(map[string]string{"/token": "service-account-jwt\n"}), Method: MethodKubernetes,
			Mount: "", Role: "gpsu", TokenFile: "/token", RoleID: "", SecretIDFile: "",
		},
		Address: server.URL, Namespace: "lab", ServerName: "", CA: nil, Timeout: time.Second, AllowHTTP: true,
	})
	require.NoError(t, err)

	return fake, client
}

// TestRead covers reading a secret with Kubernetes auth. The client logs in
// once and keeps its token for the next read. Every read carries the
// request header, the token, and the namespace.
func TestRead(t *testing.T) {
	t.Parallel()

	fake, client := newFake(t)

	for range 2 {
		value, version, err := client.Read(t.Context(), testRef)
		require.NoError(t, err)
		assert.Equal(t, secret.Secret("calvin"), value)
		assert.Equal(t, 7, version)
	}

	assert.Equal(t, []map[string]string{{"role": "gpsu", "jwt": "service-account-jwt"}}, fake.logins)
	assert.Equal(t, "token-1", fake.headers.Get("X-Vault-Token"))
	assert.Equal(t, "lab", fake.headers.Get("X-Vault-Namespace"))

	resolved, err := client.Secret(testRef).Resolve(t.Context())
	require.NoError(t, err)
	assert.Equal(t, secret.Secret("calvin"), resolved)
}

// TestReadLogsInAgain covers a token Vault no longer accepts. It also covers
// one near the end of its lease. Either way the client logs in again.
func TestReadLogsInAgain(t *testing.T) {
	t.Parallel()

	fake, client := newFake(t)

	_, _, err := client.Read(t.Context(), testRef)
	require.NoError(t, err)

	fake.mu.Lock()
	fake.valid = map[string]bool{}
	fake.mu.Unlock()

	_, _, err = client.Read(t.Context(), testRef)
	require.NoError(t, err)
	assert.Equal(t, 2, fake.loginCount(), "a refused token gets a fresh login")

	client.expires = time.Now().Add(-time.Second)

	_, _, err = client.Read(t.Context(), testRef)
	require.NoError(t, err)
	assert.Equal(t, 3, fake.loginCount(), "an expiring token is replaced")
}

// TestReadFails covers each way a read fails. The key may be missing. Its
// value may not be a string. Vault may be sealed. Vault may also refuse the
// read even after a fresh login.
func TestReadFails(t *testing.T) {
	t.Parallel()

	fake, client := newFake(t)

	_, _, err := client.Read(t.Context(), Ref{Mount: "secret", Path: "gpsu/r730xd", Key: "missing"})
	require.ErrorIs(t, err, ErrResponse)

	_, _, err = client.Read(t.Context(), Ref{Mount: "secret", Path: "gpsu/r730xd", Key: "port"})
	require.ErrorIs(t, err, ErrResponse)

	_, _, err = client.Read(t.Context(), Ref{Mount: "secret", Path: "gpsu/other", Key: "password"})
	require.ErrorIs(t, err, ErrNotFound)

	fake.mu.Lock()
	fake.status = http.StatusServiceUnavailable
	fake.mu.Unlock()

	_, _, err = client.Read(t.Context(), testRef)
	require.ErrorIs(t, err, ErrSealed)
	assert.Contains(t, err.Error(), "Vault is sealed")

	fake.mu.Lock()
	fake.status = http.StatusForbidden
	fake.mu.Unlock()

	_, _, err = client.Read(t.Context(), testRef)
	require.ErrorIs(t, err, ErrForbidden)
	assert.NotContains(t, err.Error(), "calvin")
}

// TestAppRole covers AppRole auth. The secret ID comes from its file.
func TestAppRole(t *testing.T) {
	t.Parallel()

	fake, client := newFake(t)
	client.cfg.Auth = Auth{
		Read: files(map[string]string{"/secret-id": "s-123\n"}), Method: MethodAppRole, Mount: "",
		Role: "", TokenFile: "", RoleID: "r-456", SecretIDFile: "/secret-id",
	}

	_, _, err := client.Read(t.Context(), testRef)
	require.NoError(t, err)
	assert.Equal(t, []map[string]string{{"role_id": "r-456", "secret_id": "s-123"}}, fake.logins)
}

// TestTokenFile covers a token from a file. The client never logs in. It
// leaves the token alone when it closes.
func TestTokenFile(t *testing.T) {
	t.Parallel()

	fake, client := newFake(t)
	fake.valid["agent-token"] = true
	client.cfg.Auth = Auth{
		Read: files(map[string]string{"/token": "agent-token\n"}), Method: MethodToken, Mount: "",
		Role: "", TokenFile: "/token", RoleID: "", SecretIDFile: "",
	}

	_, _, err := client.Read(t.Context(), testRef)
	require.NoError(t, err)
	require.NoError(t, client.Close(t.Context()))
	assert.Zero(t, fake.loginCount())
	assert.Empty(t, fake.revoked)
}

// TestClose covers revoking the client's own token when it stops.
func TestClose(t *testing.T) {
	t.Parallel()

	fake, client := newFake(t)

	require.NoError(t, client.Close(t.Context()), "no token yet, so nothing to revoke")

	_, _, err := client.Read(t.Context(), testRef)
	require.NoError(t, err)
	require.NoError(t, client.Close(t.Context()))
	assert.Equal(t, []string{"token-1"}, fake.revoked)
}

// TestLoginFails covers a credential file that cannot be read. No request
// reaches Vault.
func TestLoginFails(t *testing.T) {
	t.Parallel()

	fake, client := newFake(t)
	client.cfg.Auth.TokenFile = "/missing"

	_, _, err := client.Read(t.Context(), testRef)
	require.ErrorIs(t, err, fs.ErrNotExist)
	assert.Zero(t, fake.loginCount())
}

// TestNewRejects covers configurations the client cannot use.
func TestNewRejects(t *testing.T) {
	t.Parallel()

	read := files(nil)
	kubernetes := Auth{
		Read: read, Method: MethodKubernetes, Mount: "", Role: "gpsu", TokenFile: "/token", RoleID: "",
		SecretIDFile: "",
	}

	tests := map[string]Config{
		"no address":  {Address: "", Auth: kubernetes},
		"plain http":  {Address: "http://vault.example", Auth: kubernetes},
		"other":       {Address: "ftp://vault.example", Auth: kubernetes},
		"bad CA":      {Address: "https://vault.example", Auth: kubernetes, CA: []byte("not a certificate")},
		"no reader":   {Address: "https://vault.example", Auth: Auth{Method: MethodToken, TokenFile: "/t"}},
		"no role":     {Address: "https://vault.example", Auth: Auth{Read: read, Method: MethodJWT, TokenFile: "/t"}},
		"no jwt file": {Address: "https://vault.example", Auth: Auth{Read: read, Method: MethodKubernetes, Role: "r"}},
		"no role ID":  {Address: "https://vault.example", Auth: Auth{Read: read, Method: MethodAppRole}},
		"no token":    {Address: "https://vault.example", Auth: Auth{Read: read, Method: MethodToken}},
		"unknown":     {Address: "https://vault.example", Auth: Auth{Read: read, Method: "ldap"}},
	}

	for name, cfg := range tests {
		_, err := New(cfg)
		require.ErrorIs(t, err, ErrConfig, name)
	}
}

// TestRefPaths covers escaping a secret's path and refusing unsafe ones.
func TestRefPaths(t *testing.T) {
	t.Parallel()

	path, err := Ref{Mount: "kv/prod", Path: "/gpsu/r730 xd/", Key: "k"}.dataPath()
	require.NoError(t, err)
	assert.Equal(t, "kv/prod/data/gpsu/r730%20xd", path)

	for _, ref := range []Ref{
		{Mount: "secret", Path: "gpsu/../other", Key: "k"},
		{Mount: "secret", Path: "gpsu//r730xd", Key: "k"},
		{Mount: "", Path: "gpsu", Key: "k"},
		{Mount: "secret", Path: "gpsu", Key: ""},
	} {
		_, err = ref.dataPath()
		require.ErrorIs(t, err, ErrConfig, "%+v", ref)
	}
}

// selfSigned returns a new self-signed CA certificate in PEM.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - []byte: the certificate.
func selfSigned(t *testing.T) []byte {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "other"}, NotBefore: time.Now(),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign,
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)

	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Headers: nil, Bytes: der})
}

// TestPinnedCA covers TLS with a pinned CA. Vault's own CA is trusted.
// Another CA is not trusted even when the system trusts it.
func TestPinnedCA(t *testing.T) {
	t.Parallel()

	fake, _ := newFake(t)
	server := httptest.NewTLSServer(fake)
	t.Cleanup(server.Close)

	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Headers: nil, Bytes: server.Certificate().Raw})
	otherCA := selfSigned(t)

	for name, test := range map[string]struct {
		ca []byte
		ok bool
	}{"own CA": {ca: ca, ok: true}, "other CA": {ca: otherCA, ok: false}} {
		client, err := New(Config{
			Auth: Auth{
				Read: files(map[string]string{"/token": "jwt"}), Method: MethodKubernetes, Mount: "",
				Role: "gpsu", TokenFile: "/token", RoleID: "", SecretIDFile: "",
			},
			Address: server.URL, Namespace: "", ServerName: "example.com", CA: test.ca, Timeout: time.Second,
			AllowHTTP: false,
		})
		require.NoError(t, err)

		_, _, err = client.Read(t.Context(), testRef)
		if test.ok {
			require.NoError(t, err, name)
		} else {
			require.Error(t, err, name)
		}
	}
}

// TestNoRedirects covers a redirect. The client never follows it. Its token
// therefore cannot be sent elsewhere.
func TestNoRedirects(t *testing.T) {
	t.Parallel()

	_, client := newFake(t)
	redirect := httptest.NewServer(http.RedirectHandler("http://elsewhere.example/", http.StatusTemporaryRedirect))
	t.Cleanup(redirect.Close)

	client.base.Host = redirect.Listener.Addr().String()

	_, _, err := client.Read(t.Context(), testRef)
	require.ErrorIs(t, err, ErrResponse)
}

// TestTimeout covers a Vault that never answers. The read fails once the
// client's timeout passes.
func TestTimeout(t *testing.T) {
	t.Parallel()

	stalled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-stalled }))
	t.Cleanup(func() {
		close(stalled)
		server.Close()
	})

	_, client := newFake(t)
	client.base.Host = server.Listener.Addr().String()
	client.cfg.Timeout = 50 * time.Millisecond

	start := time.Now()
	_, _, err := client.Read(t.Context(), testRef)
	require.Error(t, err)
	assert.Less(t, time.Since(start), 2*time.Second)
}

// TestReadDoesNotWait covers a read that hangs. Another read goes ahead
// meanwhile. The client holds no lock across a request.
func TestReadDoesNotWait(t *testing.T) {
	t.Parallel()

	fake, client := newFake(t)
	stalled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.Contains(request.URL.Path, "/slow") {
			<-stalled
		}

		fake.ServeHTTP(writer, request)
	}))
	t.Cleanup(func() {
		close(stalled)
		server.Close()
	})

	client.base.Host = server.Listener.Addr().String()
	client.cfg.Timeout = 10 * time.Second

	_, _, err := client.Read(t.Context(), testRef)
	require.NoError(t, err, "log in first")

	go func() { _, _, _ = client.Read(t.Context(), Ref{Mount: "secret", Path: "slow", Key: "password"}) }()

	time.Sleep(50 * time.Millisecond)

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	value, _, err := client.Read(ctx, testRef)
	require.NoError(t, err)
	assert.Equal(t, secret.Secret("calvin"), value)
}
