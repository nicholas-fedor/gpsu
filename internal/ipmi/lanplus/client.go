// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package lanplus

import (
	"context"
	"sync"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// Client sends requests to one BMC over a session it opens on first use and
// reopens after any failure.
//
// A BMC reset, a network outage, or an idle timeout ends a session without
// notice. The request that finds out fails, and the next one opens a fresh
// session, so a long-running controller heals without restarting.
type Client struct {
	// session is the current session, or nil when none is open.
	session *Session

	// cfg is the BMC configuration.
	cfg Config

	// mu serializes requests and guards session.
	mu sync.Mutex
}

var _ ipmi.Sender = (*Client)(nil)

// NewClient returns a client for one BMC. It opens no session until the first
// request.
//
// Parameters:
//   - cfg: the BMC address, credentials, and session settings.
//
// Returns:
//   - *Client: the client.
func NewClient(cfg Config) *Client {
	return &Client{session: nil, cfg: cfg, mu: sync.Mutex{}}
}

// Close closes the current session, if any. The client can still be used, and
// opens a new session on the next request.
//
// Parameters:
//   - ctx: cancellation for the Close Session request.
//
// Returns:
//   - error: a failure to close the socket.
func (c *Client) Close(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.session == nil {
		return nil
	}

	err := c.session.Close(ctx)

	c.session = nil

	return err
}

// Send sends one request, opening a session first when none is open.
//
// Parameters:
//   - ctx: cancellation and deadline for opening the session and the
//     exchange.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response, whatever its completion code.
//   - error: a failure to open the session or to exchange the request. The
//     session is dropped either way, and the next request opens a new one.
func (c *Client) Send(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.session == nil {
		session, err := Open(ctx, c.cfg)
		if err != nil {
			return ipmi.Response{}, err
		}

		c.session = session
	}

	resp, err := c.session.Send(ctx, req)
	if err != nil {
		c.session = nil

		return ipmi.Response{}, err
	}

	return resp, nil
}
