// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// serve returns a client of a test server that answers with a handler.
//
// Parameters:
//   - t: the test.
//   - handler: answers each request.
//
// Returns:
//   - *Client: the client.
func serve(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	base, err := url.Parse(server.URL + "/gpsu")
	require.NoError(t, err)

	return New(Config{Server: base, Tokens: Static("gpsu_secret")}, server.Client())
}

// TestDo covers a request and its response. The path sits under the
// server's base path and /api/v1. The token goes as a bearer token. A body
// goes as JSON. The JSON response decodes.
func TestDo(t *testing.T) {
	t.Parallel()

	client := serve(t, func(writer http.ResponseWriter, request *http.Request) {
		assert.Equal(t, http.MethodPut, request.Method)
		assert.Equal(t, "/gpsu/api/v1/servers/r730xd/override", request.URL.Path)
		assert.Equal(t, "Bearer gpsu_secret", request.Header.Get("Authorization"))
		assert.Equal(t, "application/json", request.Header.Get("Content-Type"))

		body, err := io.ReadAll(request.Body)
		assert.NoError(t, err)
		assert.JSONEq(t, `{"kind":"auto"}`, string(body))

		_, _ = writer.Write([]byte(`{"actor":"nick"}`))
	})

	var reply struct {
		Actor string `json:"actor"`
	}

	require.NoError(t, client.Do(t.Context(), http.MethodPut, "/servers/r730xd/override",
		map[string]string{"kind": "auto"}, &reply))
	assert.Equal(t, "nick", reply.Actor)
	assert.Equal(t, "/gpsu", client.Server().Path)

	require.NoError(t, client.Do(t.Context(), http.MethodPut, "/servers/r730xd/override",
		map[string]string{"kind": "auto"}, nil), "a response nobody reads is not decoded")
}

// TestDoPath covers a path with a part that joining it to the server's URL
// would drop. An empty server name or one of ".." gives such a path. The
// request is never sent.
func TestDoPath(t *testing.T) {
	t.Parallel()

	client := serve(t, func(http.ResponseWriter, *http.Request) {
		assert.Fail(t, "the request was sent")
	})

	for _, path := range []string{"/servers/../curve", "/servers/./curve", "/servers//curve", "/servers/", ""} {
		err := client.Do(t.Context(), http.MethodGet, path, nil, nil)
		require.ErrorIs(t, err, ErrPath, path)
		assert.Contains(t, err.Error(), strconv.Quote(path))
	}
}

// TestDoErrors covers each kind of error response. The API's own words
// follow the error. Without them the status says what happened. A response
// that is not JSON is refused.
func TestDoErrors(t *testing.T) {
	t.Parallel()

	for code, want := range map[int]error{
		http.StatusUnauthorized: ErrUnauthorized, http.StatusForbidden: ErrForbidden,
		http.StatusNotFound: ErrNotFound, http.StatusBadRequest: ErrRefused,
	} {
		client := serve(t, func(writer http.ResponseWriter, _ *http.Request) {
			writer.WriteHeader(code)
			assert.NoError(t, json.NewEncoder(writer).Encode(map[string]string{"error": "because"}))
		})

		err := client.Do(t.Context(), http.MethodGet, "/servers", nil, nil)
		require.ErrorIs(t, err, want, "%+v", code)
		assert.Contains(t, err.Error(), ": because", "%+v", code)
	}

	bare := serve(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusBadGateway)
	})

	err := bare.Do(t.Context(), http.MethodGet, "/servers", nil, nil)
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "Bad Gateway")

	garbled := serve(t, func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte("<html>"))
	})

	var into []string

	require.ErrorIs(t, garbled.Do(t.Context(), http.MethodGet, "/servers", nil, &into), ErrRefused)
}

// TestDoUnreachable covers a server that does not answer. It also covers a
// body that cannot be encoded and a token that cannot be had.
func TestDoUnreachable(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.NotFoundHandler())
	base, err := url.Parse(server.URL)
	require.NoError(t, err)
	server.Close()

	client := New(Config{Server: base, Tokens: Static("gpsu_secret")}, nil)
	require.ErrorIs(t, client.Do(t.Context(), http.MethodGet, "/servers", nil, nil), ErrUnreachable)

	require.Error(t, client.Do(t.Context(), http.MethodPut, "/servers", func() {}, nil))

	expired := New(Config{Server: base, Tokens: failingTokens{}}, nil)
	require.ErrorIs(t, expired.Do(t.Context(), http.MethodGet, "/servers", nil, nil), ErrUnauthorized)
}

// failingTokens is a token source whose sign-in ended.
type failingTokens struct{}

// Token fails.
//
// Returns:
//   - secret.Secret: "".
//   - error: always.
func (failingTokens) Token(context.Context) (secret.Secret, error) {
	return "", errors.New("sign in again")
}
