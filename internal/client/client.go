// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Config is which gpsu server to call and how to authenticate.
type Config struct {
	// Server is the server's base URL such as https://gpsu.example.
	Server *url.URL

	// Tokens give the bearer token sent with each request.
	Tokens TokenSource
}

// TokenSource gives the bearer token for a request.
type TokenSource interface {
	// Token returns a token that is valid now.
	//
	// Parameters:
	//   - ctx: cancellation of any refresh.
	//
	// Returns:
	//   - secret.Secret: the token.
	//   - error: a token that cannot be had such as a sign-in that ended.
	Token(ctx context.Context) (secret.Secret, error)
}

// Static is a token that never changes. A personal API token is one.
type Static secret.Secret

// Client calls one gpsu server's JSON API.
type Client struct {
	// http sends the requests.
	http *http.Client

	// cfg is the server and the token.
	cfg Config
}

// errorBody is the API's error response.
type errorBody struct {
	// Error says what went wrong.
	Error string `json:"error"`
}

// Limits of a request.
const (
	// timeout bounds one request.
	timeout = 30 * time.Second

	// maxBody bounds a response body.
	maxBody = 16 << 20

	// apiPath is the JSON API's path on the server.
	apiPath = "/api/v1"
)

// Errors of a request. Each wraps the API's own words when it sent any.
var (
	// ErrUnreachable reports a server that did not answer.
	ErrUnreachable = errors.New("client: the server did not answer")

	// ErrUnauthorized reports a token the server does not accept.
	ErrUnauthorized = errors.New("client: the server does not accept the token")

	// ErrForbidden reports a request the user's role may not make.
	ErrForbidden = errors.New("client: not allowed")

	// ErrNotFound reports something the server does not have.
	ErrNotFound = errors.New("client: not found")

	// ErrRefused reports any other request the server refused.
	ErrRefused = errors.New("client: the server refused the request")

	// ErrPath reports a path with a part that is empty, "." or "..". Joining
	// it to the server's URL would drop that part and ask for a different
	// path. The request is never sent.
	ErrPath = errors.New(`client: a part of the path is empty, "." or ".."`)
)

// New returns a client.
//
// Parameters:
//   - cfg: the server and the token.
//   - httpClient: sends the requests, or nil for one with a 30-second
//     timeout.
//
// Returns:
//   - *Client: the client.
func New(cfg Config, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: timeout}
	}

	return &Client{http: httpClient, cfg: cfg}
}

// Do sends a request to the API and decodes its JSON response.
//
// Parameters:
//   - ctx: cancellation.
//   - method: the HTTP method.
//   - path: the path under /api/v1 such as "/servers". Each name in it is
//     escaped.
//   - body: the JSON request body, or nil for none.
//   - into: where the response decodes, or nil to discard it.
//
// Returns:
//   - error: [ErrPath], [ErrUnreachable], [ErrUnauthorized], [ErrForbidden],
//     [ErrNotFound], or [ErrRefused]. A token that cannot be had wraps
//     [ErrUnauthorized].
func (c *Client) Do(ctx context.Context, method, path string, body, into any) error {
	request, err := c.request(ctx, method, path, body)
	if err != nil {
		return err
	}

	response, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}

	defer response.Body.Close()

	data, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return fmt.Errorf("%w: read the response: %w", ErrUnreachable, err)
	}

	if response.StatusCode >= http.StatusBadRequest {
		return statusError(response.StatusCode, data)
	}

	if into == nil {
		return nil
	}

	err = json.Unmarshal(data, into)
	if err != nil {
		return fmt.Errorf("%w: the response is not the JSON expected: %w", ErrRefused, err)
	}

	return nil
}

// Token returns the token.
//
// Returns:
//   - secret.Secret: the token.
//   - error: nil.
func (s Static) Token(context.Context) (secret.Secret, error) {
	return secret.Secret(s), nil
}

// Server returns the server's base URL.
//
// Returns:
//   - *[url.URL]: the URL.
func (c *Client) Server() *url.URL {
	return c.cfg.Server
}

// request builds an authenticated request.
//
// Parameters:
//   - ctx: cancellation.
//   - method: the HTTP method.
//   - path: the path under /api/v1.
//   - body: the JSON request body, or nil for none.
//
// Returns:
//   - *[http.Request]: the request.
//   - error: [ErrPath], a body that does not encode, or [ErrUnauthorized]
//     for a token that cannot be had.
func (c *Client) request(ctx context.Context, method, path string, body any) (*http.Request, error) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if slices.ContainsFunc(parts, func(part string) bool { return part == "" || part == "." || part == ".." }) {
		return nil, fmt.Errorf("%w: %q", ErrPath, path)
	}

	var reader io.Reader = http.NoBody

	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("client: encode the request: %w", err)
		}

		reader = bytes.NewReader(data)
	}

	//nolint:gosec // G125: each caller escapes the names it puts in the path.
	request, err := http.NewRequestWithContext(ctx, method, c.cfg.Server.JoinPath(apiPath, path).String(), reader)
	if err != nil {
		return nil, fmt.Errorf("client: build the request: %w", err)
	}

	token, err := c.cfg.Tokens.Token(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnauthorized, err)
	}

	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+token.Reveal())

	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	return request, nil
}

// statusError turns an error response into an error. The API's own words
// follow the sentinel when the body has them.
//
// Parameters:
//   - code: the status code.
//   - data: the response body.
//
// Returns:
//   - error: the error.
func statusError(code int, data []byte) error {
	sentinel := ErrRefused

	switch code {
	case http.StatusUnauthorized:
		sentinel = ErrUnauthorized
	case http.StatusForbidden:
		sentinel = ErrForbidden
	case http.StatusNotFound:
		sentinel = ErrNotFound
	default:
	}

	var body errorBody

	if json.Unmarshal(data, &body) == nil && body.Error != "" {
		return fmt.Errorf("%w: %s", sentinel, body.Error)
	}

	return fmt.Errorf("%w: %s", sentinel, http.StatusText(code))
}
