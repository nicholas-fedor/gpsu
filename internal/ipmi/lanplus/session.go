// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package lanplus

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
)

// Session is an authenticated and encrypted RMCP+ session with one BMC. It
// sends one request at a time and is safe for concurrent use.
type Session struct {
	// transport carries the session's datagrams.
	transport *transport

	// keys sign and encrypt the session's packets.
	keys *rmcpplus.SessionKeys

	// suite is the negotiated cipher suite.
	suite rmcpplus.CipherSuite

	// mu serializes requests and guards the fields below it.
	mu sync.Mutex

	// consoleID is the remote console session ID (SIDM).
	consoleID uint32

	// bmcID is the managed system session ID (SIDC).
	bmcID uint32

	// sequence is the last session sequence number sent.
	sequence uint32

	// requestSequence is the last IPMI requester sequence number sent.
	requestSequence uint8

	// tag is the last session setup message tag sent.
	tag uint8

	// guid is the BMC's managed system GUID.
	guid ipmi.GUID

	// privilege is the session's current privilege level.
	privilege ipmi.Privilege

	// closed reports a session that was closed or failed.
	closed bool
}

// closeTimeout bounds the Close Session request sent when a session closes.
const closeTimeout = time.Second

// Session errors.
var (
	// ErrSessionClosed reports a request on a closed session.
	ErrSessionClosed = errors.New("lanplus: session closed")

	// ErrAuthentication reports a RAKP exchange that failed to authenticate.
	// The most common cause is a wrong password.
	ErrAuthentication = errors.New("lanplus: authentication failed")

	// ErrPassword reports a password that could not be fetched. The login then
	// never reached the BMC.
	ErrPassword = errors.New("lanplus: password unavailable")

	// ErrUnsupportedBMC reports a BMC channel that does not accept RMCP+.
	ErrUnsupportedBMC = errors.New("lanplus: BMC does not support IPMI v2.0 RMCP+")

	// ErrPrivilege reports a session that could not reach the configured
	// privilege level.
	ErrPrivilege = errors.New("lanplus: privilege level not granted")
)

var _ ipmi.Sender = (*Session)(nil)

// Open establishes an authenticated, encrypted session with a BMC.
//
// Parameters:
//   - ctx: cancellation and deadline for the whole handshake.
//   - cfg: the BMC address, credentials, and session settings.
//
// Returns:
//   - *Session: the active session. Close it when done. A BMC allows only a
//     few sessions at a time.
//   - error: [ErrInvalidConfig], [ErrPassword], [ErrTimeout],
//     [ErrUnsupportedBMC], [ErrAuthentication], [ErrPrivilege], an
//     [rmcpplus.StatusError], or a socket failure.
func Open(ctx context.Context, cfg Config) (*Session, error) {
	cfg, suites, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}

	password, err := cfg.password(ctx)
	if err != nil {
		return nil, err
	}

	link, err := dial(ctx, cfg.Address, cfg.Timeout, cfg.Retries)
	if err != nil {
		return nil, err
	}

	session := &Session{
		transport:       link,
		keys:            nil,
		suite:           rmcpplus.CipherSuite{},
		mu:              sync.Mutex{},
		consoleID:       0,
		bmcID:           0,
		sequence:        0,
		requestSequence: 0,
		tag:             0,
		guid:            ipmi.GUID{},
		privilege:       ipmi.PrivilegeUser,
		closed:          false,
	}

	err = session.handshake(ctx, cfg, password, suites)
	if err != nil {
		// Once RAKP Message 4 is verified the BMC holds an active session. A
		// later failure such as a refused privilege level closes it.
		// Otherwise it would take one of the BMC's few session slots until it
		// times out. Before RAKP Message 4 is verified, only the socket is
		// released.
		_ = session.Close(context.WithoutCancel(ctx))

		return nil, err
	}

	return session, nil
}

// Close sends Close Session and releases the socket. It is safe to call more
// than once.
//
// IPMI v2.0 rev 1.1 §22.19. The Close Session request is best effort: a BMC
// that does not answer drops the session when it times out.
//
// Parameters:
//   - ctx: cancellation for the Close Session request.
//
// Returns:
//   - error: a failure to close the socket.
func (s *Session) Close(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.closeLocked(ctx)
}

// Privilege returns the session's current privilege level.
//
// Returns:
//   - ipmi.Privilege: the level set by the handshake.
func (s *Session) Privilege() ipmi.Privilege {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.privilege
}

// Send sends one IPMI request in the session and waits for its response.
//
// Parameters:
//   - ctx: cancellation and deadline for the exchange.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response for any completion code.
//   - error: [ErrSessionClosed], [ErrTimeout], or a socket failure. Any error
//     closes the session. Its state is no longer known after an error.
func (s *Session) Send(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ipmi.Response{Data: nil, GUID: s.guid, Code: 0}, ErrSessionClosed
	}

	resp, err := s.roundTrip(ctx, req)

	resp.GUID = s.guid

	if err != nil {
		// The BMC may still hold the session. An iDRAC holds only a few. The
		// session is closed there even when ctx ended.
		_ = s.closeLocked(context.WithoutCancel(ctx)) //nolint:errcheck // Best effort, the request's error matters.
	}

	return resp, err
}

// Suite returns the negotiated cipher suite.
//
// Returns:
//   - rmcpplus.CipherSuite: the suite.
func (s *Session) Suite() rmcpplus.CipherSuite {
	return s.suite
}

// closeLocked sends Close Session (IPMI v2.0 rev 1.1 §22.19) as a best
// effort. It then closes the socket. The caller holds s.mu.
//
// Parameters:
//   - ctx: cancellation for the Close Session request. The request also has
//     a short deadline of its own.
//
// Returns:
//   - error: a failure to close the socket.
func (s *Session) closeLocked(ctx context.Context) error {
	if s.closed {
		return nil
	}

	s.closed = true

	if s.keys != nil {
		closeCtx, cancel := context.WithTimeout(ctx, closeTimeout)

		_, _ = s.roundTrip(closeCtx, ipmi.CloseSessionRequest(s.bmcID)) //nolint:errcheck // Best effort.

		cancel()
	}

	return s.transport.close()
}

// isSessionReply reports whether a decoded packet is an IPMI reply in this
// session. Such a reply is authenticated and encrypted. The negotiated suite
// requires both. It is also addressed to the remote console's session ID.
//
// Parameters:
//   - packet: the decoded packet.
//
// Returns:
//   - bool: true for a reply in this session.
func (s *Session) isSessionReply(packet rmcpplus.Packet) bool {
	return packet.Authenticated && packet.Encrypted &&
		packet.SessionID == s.consoleID && packet.PayloadType == rmcpplus.PayloadIPMI
}

// nextSequence returns the next outbound session sequence number. It skips
// zero. Zero marks packets outside a session. IPMI v2.0 rev 1.1 Table 13-8.
//
// Returns:
//   - uint32: the sequence number.
func (s *Session) nextSequence() uint32 {
	s.sequence++
	if s.sequence == 0 {
		s.sequence++
	}

	return s.sequence
}

// remote returns the address the session's datagrams go to.
//
// Returns:
//   - string: the BMC's IP address and port.
func (s *Session) remote() string {
	return s.transport.conn.RemoteAddr().String()
}

// roundTrip exchanges one request with the session locked.
//
// Every attempt gets a new session sequence number. The reply must be
// authenticated and encrypted and carry this session's ID. It must also answer
// this request's network function, command, and requester sequence number.
//
// Parameters:
//   - ctx: cancellation and deadline for the exchange.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response.
//   - error: [ErrTimeout], the context's error, or a socket failure.
func (s *Session) roundTrip(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	s.requestSequence = (s.requestSequence + 1) & ipmi.SequenceMask

	message := ipmi.EncodeRequest(req, s.requestSequence)
	want := ipmi.Header{NetFn: req.NetFn.Response(), Command: req.Command, Sequence: s.requestSequence}

	var resp ipmi.Response

	build := func() ([]byte, error) {
		return rmcpplus.Encode(rmcpplus.Packet{
			Payload:       message,
			SessionID:     s.bmcID,
			Sequence:      s.nextSequence(),
			PayloadType:   rmcpplus.PayloadIPMI,
			Encrypted:     true,
			Authenticated: true,
		}, s.keys, rand.Reader)
	}

	accept := func(datagram []byte) bool {
		packet, err := rmcpplus.Decode(datagram, s.keys)
		if err != nil || !s.isSessionReply(packet) {
			return false
		}

		header, decoded, err := ipmi.DecodeResponse(packet.Payload)
		if err != nil || header != want {
			return false
		}

		resp = decoded

		return true
	}

	err := s.transport.exchange(ctx, build, accept)
	if err != nil {
		return ipmi.Response{}, fmt.Errorf("netfn 0x%02X command 0x%02X: %w", uint8(req.NetFn), req.Command, err)
	}

	return resp, nil
}
