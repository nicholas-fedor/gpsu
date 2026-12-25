// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fakebmc

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
)

// Server is a running fake BMC.
type Server struct {
	// conn is the listening UDP socket.
	conn *net.UDPConn

	// sessions holds pending and active sessions by managed system session ID.
	sessions map[uint32]*session

	// done closes when the serve loop exits.
	done chan struct{}

	// blips counts each sensor's next reads that come back unavailable, by
	// sensor number.
	blips map[uint8]int

	// handled records every request passed to the handler in order.
	handled []ipmi.Request

	// cfg is the server's configuration with defaults applied.
	cfg Config

	// drop is how many inbound datagrams to ignore before answering again.
	drop int

	// opened counts sessions that completed RAKP Message 4.
	opened int

	// mu guards every field below it and the fields above it that change.
	mu sync.Mutex

	// reservation is the current SDR repository reservation ID.
	reservation uint16

	// fans is the fan control state that Dell's OEM commands change.
	fans FanState
}

// session is one session. It is pending until RAKP Message 3 is verified.
type session struct {
	// keys sign and encrypt the session's packets once it is active.
	keys *rmcpplus.SessionKeys

	// user is the account that logged in. RAKP Message 1 sets it.
	user *User

	// handshake holds the RAKP values.
	handshake rmcpplus.Handshake

	// sequence is the last outbound session sequence number.
	sequence uint32

	// maxPrivilege is the highest level the Open Session Response allowed.
	maxPrivilege ipmi.Privilege

	// privilege is the session's current privilege level.
	privilege ipmi.Privilege
}

// localhost is the default listen address.
const localhost = "127.0.0.1:0"

// readBuffer is the receive buffer size.
const readBuffer = 2048

// errListen reports a failure to open the UDP socket.
var errListen = errors.New("fakebmc: listen")

// Start opens the UDP socket and serves until [Server.Close].
//
// Parameters:
//   - cfg: the fake BMC's configuration.
//
// Returns:
//   - *Server: the running server.
//   - error: a failure to listen.
func Start(cfg Config) (*Server, error) {
	server := New(cfg)

	if server.cfg.ListenAddress == "" {
		server.cfg.ListenAddress = localhost
	}

	address, err := net.ResolveUDPAddr("udp", server.cfg.ListenAddress)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errListen, err)
	}

	server.conn, err = net.ListenUDP("udp", address)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errListen, err)
	}

	server.done = make(chan struct{})

	go server.serve()

	return server, nil
}

// New returns a fake BMC that only answers in process through
// [Server.Send]. It opens no socket. Tests driven by [testing/synctest] can
// therefore use it.
//
// Parameters:
//   - cfg: the fake BMC's configuration.
//
// Returns:
//   - *Server: the fake BMC.
func New(cfg Config) *Server {
	if cfg.Handler == nil {
		cfg.Handler = DefaultHandler
	}

	if len(cfg.Suites) == 0 {
		cfg.Suites = []rmcpplus.CipherSuite{rmcpplus.Suite3, rmcpplus.Suite17}
	}

	return &Server{
		conn:        nil,
		sessions:    map[uint32]*session{},
		done:        nil,
		handled:     nil,
		cfg:         cfg,
		mu:          sync.Mutex{},
		drop:        0,
		opened:      0,
		fans:        FanState{Speed: 0, Manual: false, PCIeCooling: true},
		blips:       map[uint8]int{},
		reservation: 0,
	}
}

// ActiveSessions returns how many sessions are active now.
//
// Returns:
//   - int: the number of sessions that finished RAKP and are not closed.
func (s *Server) ActiveSessions() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	active := 0

	for _, sess := range s.sessions {
		if sess.keys != nil {
			active++
		}
	}

	return active
}

// Addr returns the address the server listens on.
//
// Returns:
//   - string: the host and port, or empty for an in-process server.
func (s *Server) Addr() string {
	if s.conn == nil {
		return ""
	}

	return s.conn.LocalAddr().String()
}

// Close stops the server and waits for its serve loop to exit.
//
// Returns:
//   - error: a failure to close the socket.
func (s *Server) Close() error {
	if s.conn == nil {
		return nil
	}

	err := s.conn.Close()
	<-s.done

	if err != nil {
		return fmt.Errorf("fakebmc: close: %w", err)
	}

	return nil
}

// Drop makes the server ignore the next n datagrams it receives.
//
// Parameters:
//   - n: how many datagrams to ignore.
func (s *Server) Drop(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.drop = n
}

// ExpireSessions forgets every session. A BMC reset or an idle timeout does
// the same.
func (s *Server) ExpireSessions() {
	s.mu.Lock()
	defer s.mu.Unlock()

	clear(s.sessions)
}

// Handled returns every request passed to the handler so far.
//
// Returns:
//   - []ipmi.Request: the requests from oldest to newest.
func (s *Server) Handled() []ipmi.Request {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.handled)
}

// Opened returns how many sessions completed authentication so far.
//
// Returns:
//   - int: the count.
func (s *Server) Opened() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.opened
}

// authCapabilities returns the Get Channel Authentication Capabilities data.
// It describes channel 1 with IPMI v2.0 extended data. It offers password
// authentication and non-null user names. It reports RMCP+ support unless
// disabled.
//
// Returns:
//   - []byte: the response data after the completion code.
func (s *Server) authCapabilities() []byte {
	const (
		channel      = 0x01
		authTypes    = 0x80 | 0x10
		nonNullUsers = 0x04
		v15Only      = 0x01
		v20AndV15    = 0x03
	)

	extended := byte(v20AndV15)
	if s.cfg.DisableRMCPPlus {
		extended = v15Only
	}

	return []byte{channel, authTypes, nonNullUsers, extended, 0, 0, 0, 0}
}

// handle returns the reply to one datagram. It returns nil when there is
// none.
//
// Parameters:
//   - datagram: the received bytes.
//
// Returns:
//   - []byte: the reply packet, or nil.
func (s *Server) handle(datagram []byte) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.drop > 0 {
		s.drop--

		return nil
	}

	format, err := rmcpplus.PeekFormat(datagram)
	if err != nil {
		return nil
	}

	if format == rmcpplus.FormatV15 {
		return s.handleV15(datagram)
	}

	id, err := rmcpplus.PeekSessionID(datagram)
	if err != nil {
		return nil
	}

	if id == 0 {
		return s.handleSetup(datagram)
	}

	return s.handleSession(id, datagram)
}

// handleV15 answers Get Channel Authentication Capabilities sent outside a
// session. IPMI v2.0 rev 1.1 §22.13, Table 22-15.
//
// Parameters:
//   - datagram: an IPMI v1.5 packet.
//
// Returns:
//   - []byte: the reply packet, or nil.
func (s *Server) handleV15(datagram []byte) []byte {
	message, err := rmcpplus.DecodeV15(datagram)
	if err != nil {
		return nil
	}

	header, req, err := ipmi.DecodeRequest(message)
	if err != nil {
		return nil
	}

	resp := ipmi.Response{Data: nil, GUID: ipmi.GUID{}, Code: ipmi.CompletionInvalidCommand}
	if req.NetFn == ipmi.NetFnApp && req.Command == ipmi.CmdGetChannelAuthCapabilities {
		resp = ipmi.Response{Data: s.authCapabilities(), GUID: ipmi.GUID{}, Code: ipmi.CompletionOK}
	}

	reply, err := rmcpplus.EncodeV15(ipmi.EncodeResponse(header, resp))
	if err != nil {
		return nil
	}

	return reply
}

// serve answers datagrams until the socket closes.
func (s *Server) serve() {
	defer close(s.done)

	buffer := make([]byte, 0, readBuffer)

	for {
		n, from, err := s.conn.ReadFromUDP(buffer[:readBuffer])
		if err != nil {
			return
		}

		reply := s.handle(buffer[:n])
		if reply != nil {
			_, _ = s.conn.WriteToUDP(reply, from) //nolint:errcheck // A lost reply looks like a lost packet.
		}
	}
}
