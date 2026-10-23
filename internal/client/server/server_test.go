// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// current is r730xd's settings as the fake API keeps them.
var current = config.Server{
	Name: "r730xd", Host: "idrac.example", Username: "gpsu", Template: "quiet", Hysteresis: new(1.0),
}

// typed hands out passwords in order as if the user typed them.
type typed struct {
	// err is returned once the passwords run out.
	err error

	// passwords are the passwords still to hand out.
	passwords []secret.Secret

	// reads counts the reads.
	reads int
}

// Read returns the next password.
//
// Returns:
//   - secret.Secret: the password.
//   - error: err once the passwords run out.
func (p *typed) Read() (secret.Secret, error) {
	p.reads++

	if len(p.passwords) == 0 {
		return "", p.err
	}

	next := p.passwords[0]
	p.passwords = p.passwords[1:]

	return next, nil
}

// fakeAPI serves the server settings routes. It records each request.
type fakeAPI struct {
	// calls are the method, path, and body of each request.
	calls []string

	// mu guards calls.
	mu sync.Mutex
}

// ServeHTTP answers a request. It echoes a change's settings back.
//
// Parameters:
//   - writer: the response.
//   - request: the request.
func (f *fakeAPI) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	body, _ := io.ReadAll(request.Body)

	f.mu.Lock()
	f.calls = append(f.calls, request.Method+" "+request.URL.Path+" "+string(body))
	f.mu.Unlock()

	var reply any

	switch {
	case request.URL.Path == "/api/v1/settings/servers" && request.Method == http.MethodGet:
		reply = []rest.ServerSettings{{Settings: current, Sealed: true, Running: true}}
	case request.URL.Path == "/api/v1/settings/servers/r730xd/test":
		reply = rest.ServerCheck{Address: "idrac.example", Firmware: "2.86"}
	case strings.HasSuffix(request.URL.Path, "/test"):
		writer.WriteHeader(http.StatusNotFound)

		return
	case request.Method == http.MethodGet && request.URL.Path == "/api/v1/settings/servers/r730xd":
		reply = rest.ServerSettings{Settings: current, Sealed: true, Running: true}
	case request.Method == http.MethodDelete:
		writer.WriteHeader(http.StatusNoContent)

		return
	case request.Method == http.MethodPost || request.Method == http.MethodPut:
		var change rest.ServerChange

		_ = json.Unmarshal(body, &change)
		reply = rest.ServerSettings{Settings: change.Settings, Sealed: change.Password != "", Running: true}
	default:
		writer.WriteHeader(http.StatusNotFound)

		return
	}

	err := json.NewEncoder(writer).Encode(reply)
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
	}
}

// requests returns what the fake API heard.
//
// Returns:
//   - []string: the method, path, and body of each request.
func (f *fakeAPI) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]string(nil), f.calls...)
}

// serve returns the service and the config of a fake API. One of its files
// holds a server's settings. Another does not. Any other name cannot be
// read.
//
// Parameters:
//   - t: the test.
//   - api: the fake API.
//   - passwords: reads the BMC passwords.
//
// Returns:
//   - *Service: the service.
//   - client.Config: the config.
func serve(t *testing.T, api *fakeAPI, passwords Passwords) (*Service, client.Config) {
	t.Helper()

	server := httptest.NewServer(api)
	t.Cleanup(server.Close)

	base, err := url.Parse(server.URL)
	require.NoError(t, err)

	files := map[string]string{
		"r730xd.yaml": "name: ignored\nhost: 192.0.2.10\nusername: root\ntemplate: balanced\nobserve: true\n",
		"other.yaml":  "color: blue\n",
	}

	readFile := func(name string) ([]byte, error) {
		text, ok := files[name]
		if !ok {
			return nil, errors.New("no such file")
		}

		return []byte(text), nil
	}

	return New(server.Client(), readFile, passwords), client.Config{Server: base, Tokens: client.Static("gpsu_secret")}
}

// TestServiceAdd covers adding a server. Flags set its settings. Its
// password is read and sent. A password in Vault needs none. A file's
// settings apply under the flags. The name comes from the argument.
func TestServiceAdd(t *testing.T) {
	t.Parallel()

	api, passwords := &fakeAPI{}, &typed{err: nil, passwords: []secret.Secret{"calvin"}, reads: 0}
	service, cfg := serve(t, api, passwords)

	host, username, template := "idrac.example", "gpsu", "quiet"
	added, err := service.Add(t.Context(), cfg, "r730xd", &Edits{Host: &host, Username: &username, Template: &template})
	require.NoError(t, err)
	assert.True(t, added.Sealed)

	_, err = service.Add(t.Context(), cfg, "r720", &Edits{
		File: "r730xd.yaml", Template: &template,
		PasswordVault: &config.VaultSecret{Mount: "", Path: "gpsu/r720", Key: "password"},
	})
	require.NoError(t, err)

	assert.Equal(t, []string{
		`POST /api/v1/settings/servers {"password":"calvin","settings":{"limits":{},"name":"r730xd",` +
			`"host":"idrac.example","username":"gpsu","template":"quiet","observe":false}}`,
		`POST /api/v1/settings/servers {"settings":{"limits":{},"passwordVault":{"path":"gpsu/r720",` +
			`"key":"password"},"name":"r720","host":"192.0.2.10","username":"root","template":"quiet",` +
			`"observe":true}}`,
	}, api.requests())
	assert.Equal(t, 1, passwords.reads, "a password in Vault needs none")
}

// TestServiceEdit covers changing a server. Without a file, it starts from
// the server's current settings and changes what the edits name. A new
// password is read only when asked for.
func TestServiceEdit(t *testing.T) {
	t.Parallel()

	api, passwords := &fakeAPI{}, &typed{err: nil, passwords: []secret.Secret{"hunter2"}, reads: 0}
	service, cfg := serve(t, api, passwords)

	observe := true
	changed, err := service.Edit(t.Context(), cfg, "r730xd", &Edits{Observe: &observe})
	require.NoError(t, err)
	assert.True(t, changed.Settings.Observe)
	assert.Equal(t, "idrac.example", changed.Settings.Host, "what the edits leave stays")

	_, err = service.Edit(t.Context(), cfg, "r730xd", &Edits{File: "r730xd.yaml", NewPassword: true})
	require.NoError(t, err)
	assert.Equal(t, 1, passwords.reads, "only the change that asks reads a password")

	calls := api.requests()
	require.Len(t, calls, 3)
	assert.Equal(t, "GET /api/v1/settings/servers/r730xd ", calls[0])
	assert.Contains(t, calls[1], `PUT /api/v1/settings/servers/r730xd {"settings":`)
	assert.Contains(t, calls[1], `"hysteresis":1`)
	assert.Contains(t, calls[2], `{"password":"hunter2","settings":`)
	assert.Contains(t, calls[2], `"host":"192.0.2.10"`)
}

// TestServiceReads covers listing, showing, testing, and removing.
func TestServiceReads(t *testing.T) {
	t.Parallel()

	api := &fakeAPI{}
	service, cfg := serve(t, api, &typed{err: nil, passwords: nil, reads: 0})

	servers, err := service.List(t.Context(), cfg)
	require.NoError(t, err)
	require.Len(t, servers, 1)

	shown, err := service.Show(t.Context(), cfg, "r730xd")
	require.NoError(t, err)
	assert.Equal(t, current, shown.Settings)

	check, err := service.Test(t.Context(), cfg, "r730xd")
	require.NoError(t, err)
	assert.Equal(t, "2.86", check.Firmware)

	require.NoError(t, service.Remove(t.Context(), cfg, "r730xd"))
	assert.Equal(t, "DELETE /api/v1/settings/servers/r730xd ", api.requests()[3])
}

// TestServiceFails covers each failure. A file may be missing or not a
// server's settings. A password may not be read. The API may refuse.
func TestServiceFails(t *testing.T) {
	t.Parallel()

	errTyped := errors.New("the passwords differ")
	service, cfg := serve(t, &fakeAPI{}, &typed{err: errTyped, passwords: nil, reads: 0})

	_, err := service.Add(t.Context(), cfg, "r730xd", &Edits{File: "missing.yaml"})
	require.ErrorContains(t, err, "read missing.yaml")

	_, err = service.Add(t.Context(), cfg, "r730xd", &Edits{File: "other.yaml"})
	require.ErrorContains(t, err, "not a server's settings")

	_, err = service.Add(t.Context(), cfg, "r730xd", &Edits{})
	require.ErrorIs(t, err, errTyped)

	_, err = service.Edit(t.Context(), cfg, "r730xd", &Edits{NewPassword: true})
	require.ErrorIs(t, err, errTyped)

	_, err = service.Edit(t.Context(), cfg, "r720", &Edits{})
	require.ErrorIs(t, err, client.ErrNotFound)

	_, err = service.Edit(t.Context(), cfg, "r730xd", &Edits{File: "other.yaml"})
	require.ErrorContains(t, err, "not a server's settings")

	_, err = service.List(t.Context(), client.Config{Server: &url.URL{Scheme: "http", Host: "127.0.0.1:1"}, Tokens: cfg.Tokens})
	require.ErrorIs(t, err, client.ErrUnreachable)

	_, err = service.Show(t.Context(), cfg, "r720")
	require.ErrorIs(t, err, client.ErrNotFound)

	_, err = service.Test(t.Context(), cfg, "r720")
	require.ErrorIs(t, err, client.ErrNotFound)

	require.ErrorIs(t, service.Remove(t.Context(), client.Config{
		Server: &url.URL{Scheme: "http", Host: "127.0.0.1:1"}, Tokens: cfg.Tokens,
	}, "r730xd"), client.ErrUnreachable)

	_, err = service.Add(t.Context(), client.Config{
		Server: &url.URL{Scheme: "http", Host: "127.0.0.1:1"}, Tokens: cfg.Tokens,
	}, "r730xd", &Edits{PasswordVault: &config.VaultSecret{Path: "p", Key: "k"}})
	require.ErrorIs(t, err, client.ErrUnreachable)
}
