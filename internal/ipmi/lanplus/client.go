// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package lanplus

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Client sends requests to one BMC over a session it opens on first use and
// reopens after any failure.
//
// A BMC reset, a network outage, or an idle timeout ends a session without
// notice. The request that finds out fails. The next one opens a fresh
// session. A long-running controller then heals without restarting.
//
// A BMC may block an address after a few failed logins. So after a login the
// BMC refuses, the client waits before it tries again. The wait starts at
// [LoginBackoff] and doubles after each refusal until it reaches
// [MaxLoginBackoff]. Requests in the meantime fail with [ErrLoginBackoff] and
// never reach the BMC. The password is resolved again at each login. The next
// attempt then picks up a rotated one.
//
// The client keeps the last password the BMC accepted. Manual fan control
// outlives a session. Handing control back then needs a fresh login. The kept
// password covers two cases. A source that fails falls back to it. One example
// is a secret manager that is down. A new password the BMC refuses is tried
// again with it. A file can change before the BMC does.
//
// The client also keeps the address where it last opened a session. The BMC's
// name is resolved again at each login. When that lookup fails, the client
// tries the kept address once. One example is a DNS server that is down. A
// host now at that address learns nothing from the try. The client checks
// the BMC's RAKP Message 2 against the password before it sends anything
// derived from it. IPMI v2.0 rev 1.1 §13.31.
type Client struct {
	// log records the client's sessions and exchanges.
	log Logger

	// retryAt is when the next login may run, or the zero time for now.
	retryAt time.Time

	// refused is the last refused login's error, or nil.
	refused error

	// session is the current session, or nil when none is open.
	session *Session

	// accepted is the last password the BMC accepted, or "".
	accepted secret.Secret

	// reached is the address of the last session opened, or "" before any.
	reached string

	// cfg is the BMC configuration.
	cfg Config

	// backoff is the wait after the next refused login.
	backoff time.Duration

	// fallbackWait bounds resolving the password once one was accepted.
	fallbackWait time.Duration

	// failing reports that the last login failed. A run of failures is then
	// logged once.
	failing bool

	// mu serializes requests and guards the fields above.
	mu sync.Mutex
}

// Logger records what a client does. Messages are static. The args are
// key-value pairs. Nothing it is given holds a secret or handshake material.
type Logger interface {
	// Trace records one IPMI exchange.
	//
	// Parameters:
	//   - ctx: the request scope.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Trace(ctx context.Context, msg string, args ...any)

	// Debug records a session closing.
	//
	// Parameters:
	//   - ctx: the request scope.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Debug(ctx context.Context, msg string, args ...any)

	// Info records a session opening or dropping.
	//
	// Parameters:
	//   - ctx: the request scope.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Info(ctx context.Context, msg string, args ...any)

	// Warn records a login that failed or fell back.
	//
	// Parameters:
	//   - ctx: the request scope.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Warn(ctx context.Context, msg string, args ...any)
}

// Log keys.
const (
	keyBMC       = "bmc"
	keyNetFn     = "netfn"
	keyCommand   = "cmd"
	keyCode      = "code"
	keyMillis    = "ms"
	keyRequest   = "request_bytes"
	keyResponse  = "response_bytes"
	keyError     = "error"
	keySuite     = "suite"
	keyPrivilege = "privilege"
	keyRetryAt   = "retry_at"
	keyAddress   = "address"
)

// Waits between refused logins.
const (
	// LoginBackoff is the wait after the first refused login. At most one
	// login a minute stays under the lockout thresholds BMCs commonly use.
	LoginBackoff = time.Minute

	// MaxLoginBackoff is the longest wait between refused logins.
	MaxLoginBackoff = 16 * time.Minute

	// FallbackWait bounds resolving the password once one was accepted. A
	// slow source then falls back to the accepted password in time to hand
	// fan control back. One example is a secret manager that hangs.
	FallbackWait = 2 * time.Second

	// loginBackoffGrowth multiplies the wait after each refused login.
	loginBackoffGrowth = 2
)

// ErrLoginBackoff reports a request made while the client waits after a
// refused login.
var ErrLoginBackoff = errors.New("lanplus: waiting after a refused login")

var _ ipmi.Sender = (*Client)(nil)

// NewClient returns a client for one BMC. It opens no session until the first
// request.
//
// Parameters:
//   - cfg: the BMC address, credentials, and session settings.
//   - log: records the client's sessions and exchanges.
//
// Returns:
//   - *Client: the client.
func NewClient(cfg Config, log Logger) *Client {
	return &Client{
		log: log, retryAt: time.Time{}, refused: nil, session: nil, accepted: "", reached: "", cfg: cfg,
		backoff: LoginBackoff, fallbackWait: FallbackWait, failing: false, mu: sync.Mutex{},
	}
}

// RefusedLogin reports whether the BMC refused a login. A request made while
// the client waits after a refusal counts too. A login that failed before it
// reached the BMC was not refused.
//
// Parameters:
//   - err: the login's or the request's error.
//
// Returns:
//   - bool: true for a refusal.
func RefusedLogin(err error) bool {
	return errors.Is(err, ErrAuthentication) || errors.Is(err, rmcpplus.ErrStatus)
}

// Close closes the current session if one is open. The client can still be
// used. It opens a new session on the next request.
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

	c.log.Debug(ctx, "BMC session closed", keyBMC, c.cfg.Address)

	return err
}

// Send sends one request. It opens a session first when none is open.
//
// Parameters:
//   - ctx: cancellation and deadline for opening the session and the
//     exchange.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response for any completion code.
//   - error: [ErrLoginBackoff] while waiting after a refused login, or a
//     failure to open the session or to exchange the request. The session
//     is dropped either way. The next request opens a new one.
func (c *Client) Send(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.session == nil {
		err := c.open(ctx)
		if err != nil {
			return ipmi.Response{}, err
		}
	}

	start := time.Now()

	resp, err := c.session.Send(ctx, req)
	if err != nil {
		c.session = nil

		c.log.Info(ctx, "BMC session dropped", keyBMC, c.cfg.Address, keyNetFn, uint8(req.NetFn),
			keyCommand, req.Command, keyError, err)

		return ipmi.Response{}, err
	}

	c.log.Trace(ctx, "IPMI exchange", keyBMC, c.cfg.Address, keyNetFn, uint8(req.NetFn), keyCommand, req.Command,
		keyCode, uint8(resp.Code), keyMillis, time.Since(start).Milliseconds(),
		keyRequest, len(req.Data), keyResponse, len(resp.Data))

	return resp, nil
}

// login opens a session with the password resolved now. It falls back to the
// last accepted password when the source fails or the BMC refuses the new
// one. Once a password was accepted, resolving waits at most
// [FallbackWait].
//
// Parameters:
//   - ctx: cancellation and deadline for opening the session.
//
// Returns:
//   - *Session: the session.
//   - error: [ErrPassword] with none accepted before, or a failure to open the
//     session.
func (c *Client) login(ctx context.Context) (*Session, error) {
	resolveCtx := ctx

	if c.accepted != "" {
		var cancel context.CancelFunc

		resolveCtx, cancel = context.WithTimeout(ctx, c.fallbackWait)
		defer cancel()
	}

	password, err := c.cfg.Password.Resolve(resolveCtx)
	if err != nil {
		if c.accepted == "" {
			return nil, fmt.Errorf("%w: %w", ErrPassword, err)
		}

		c.log.Warn(ctx, "Password unavailable, using the last accepted one", keyBMC, c.cfg.Address, keyError, err)

		password = c.accepted
	}

	session, err := c.openWith(ctx, password)
	if RefusedLogin(err) && c.accepted != "" && password != c.accepted {
		var fallbackErr error

		session, fallbackErr = c.openWith(ctx, c.accepted)
		if fallbackErr == nil {
			c.log.Warn(ctx, "BMC refused the new password, the last accepted one worked",
				keyBMC, c.cfg.Address, keyError, err)

			return session, nil
		}
	}

	if err != nil {
		return nil, err
	}

	c.accepted, c.reached = password, session.remote()

	return session, nil
}

// loginFailed records a failed login. A refusal starts or lengthens the wait
// and is always logged. Other failures are logged once per run. One example
// is an unreachable BMC.
//
// Parameters:
//   - ctx: the request scope.
//   - now: when the login started.
//   - err: the login's error.
func (c *Client) loginFailed(ctx context.Context, now time.Time, err error) {
	if RefusedLogin(err) {
		c.retryAt, c.refused = now.Add(c.backoff), err
		c.backoff = min(loginBackoffGrowth*c.backoff, MaxLoginBackoff)
		c.failing = true

		c.log.Warn(ctx, "BMC refused the login, waiting before the next", keyBMC, c.cfg.Address,
			keyRetryAt, c.retryAt.UTC().Format(time.RFC3339), keyError, err)

		return
	}

	if !c.failing {
		c.failing = true

		c.log.Warn(ctx, "BMC login failed", keyBMC, c.cfg.Address, keyError, err)
	}
}

// open opens a session unless the client is waiting after a refused login.
// A refused login starts or lengthens the wait. A successful one ends it.
//
// Parameters:
//   - ctx: cancellation and deadline for opening the session.
//
// Returns:
//   - error: [ErrLoginBackoff] wrapping the refusal, or a failure to open
//     the session.
func (c *Client) open(ctx context.Context) error {
	now := time.Now()
	if now.Before(c.retryAt) {
		return fmt.Errorf("%w until %s: %w", ErrLoginBackoff, c.retryAt.Format(time.RFC3339), c.refused)
	}

	session, err := c.login(ctx)
	if err != nil {
		c.loginFailed(ctx, now, err)

		return err
	}

	c.session, c.retryAt, c.refused, c.backoff, c.failing = session, time.Time{}, nil, LoginBackoff, false

	c.log.Info(ctx, "BMC session opened", keyBMC, c.cfg.Address, keySuite, session.Suite().ID,
		keyPrivilege, session.Privilege().String())

	return nil
}

// openWith opens a session with one password. When the BMC's name does not
// resolve, it tries the address of the last session opened.
//
// Parameters:
//   - ctx: cancellation and deadline for opening the session.
//   - password: the password.
//
// Returns:
//   - *Session: the session.
//   - error: a failure to open the session. When the kept address fails too,
//     it is the failed lookup.
func (c *Client) openWith(ctx context.Context, password secret.Secret) (*Session, error) {
	cfg := c.cfg

	cfg.Password = password

	session, err := Open(ctx, cfg)
	if err == nil {
		return session, nil
	}

	_, unresolved := errors.AsType[*net.DNSError](err)
	if !unresolved || c.reached == "" || c.reached == cfg.Address {
		return nil, err
	}

	cfg.Address = c.reached

	session, fallbackErr := Open(ctx, cfg)
	if fallbackErr != nil {
		return nil, err
	}

	c.log.Warn(ctx, "BMC name did not resolve, the last address that answered worked",
		keyBMC, c.cfg.Address, keyAddress, c.reached, keyError, err)

	return session, nil
}
