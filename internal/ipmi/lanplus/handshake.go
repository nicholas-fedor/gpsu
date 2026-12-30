// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package lanplus

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// ErrProtocol reports a reply that is well formed but does not follow the
// session setup protocol. One example is a reply with algorithms the remote
// console did not propose.
var ErrProtocol = errors.New("lanplus: protocol violation")

// handshake runs the session setup steps listed in the package documentation.
//
// Parameters:
//   - ctx: cancellation and deadline for the whole handshake.
//   - cfg: the completed configuration.
//   - password: the password resolved for this login.
//   - suites: the cipher suites to propose in order.
//
// Returns:
//   - error: the first step's failure.
func (s *Session) handshake(
	ctx context.Context, cfg Config, password secret.Secret, suites []rmcpplus.CipherSuite,
) error {
	err := s.checkChannel(ctx, cfg.Privilege)
	if err != nil {
		return err
	}

	open, err := s.openSession(ctx, cfg.Privilege, suites)
	if err != nil {
		return err
	}

	err = s.authenticate(ctx, cfg, password, open)
	if err != nil {
		return err
	}

	return s.raisePrivilege(ctx, cfg.Privilege)
}

// checkChannel sends Get Channel Authentication Capabilities outside a
// session and confirms the channel accepts IPMI v2.0 connections. IPMI v2.0
// rev 1.1 §22.13, Table 22-15.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - privilege: the privilege level to ask about.
//
// Returns:
//   - error: [ErrUnsupportedBMC], a completion code error, or an exchange
//     failure.
func (s *Session) checkChannel(ctx context.Context, privilege ipmi.Privilege) error {
	req := ipmi.GetChannelAuthCapabilitiesRequest(privilege)

	packet, err := rmcpplus.EncodeV15(ipmi.EncodeRequest(req, 0))
	if err != nil {
		return fmt.Errorf("lanplus: %w", err)
	}

	var resp ipmi.Response

	accept := func(datagram []byte) bool {
		message, decodeErr := rmcpplus.DecodeV15(datagram)
		if decodeErr != nil {
			return false
		}

		header, decoded, decodeErr := ipmi.DecodeResponse(message)
		if decodeErr != nil || header.NetFn != req.NetFn.Response() || header.Command != req.Command {
			return false
		}

		resp = decoded

		return true
	}

	err = s.transport.exchange(ctx, constant(packet), accept)
	if err != nil {
		return fmt.Errorf("lanplus: get channel authentication capabilities: %w", err)
	}

	if resp.Code != ipmi.CompletionOK {
		return &ipmi.CompletionError{NetFn: req.NetFn, Command: req.Command, Code: resp.Code}
	}

	caps, err := ipmi.ParseAuthCapabilities(resp.Data)
	if err != nil {
		return fmt.Errorf("lanplus: %w", err)
	}

	if !caps.SupportsV20 {
		return ErrUnsupportedBMC
	}

	return nil
}

// openSession proposes each cipher suite in turn until the BMC accepts one.
// IPMI v2.0 rev 1.1 §13.17 and §13.18.
//
// An administrator session asks for the highest privilege that matches the
// proposal. Common IPMI clients do the same. Set Session Privilege Level
// raises it after authentication. Any other level is asked for by name.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - privilege: the configured privilege level.
//   - suites: the cipher suites to propose in order.
//
// Returns:
//   - rmcpplus.OpenSessionResponse: the accepted response.
//   - error: the last suite's [rmcpplus.StatusError], [ErrProtocol], or an
//     exchange failure.
func (s *Session) openSession(
	ctx context.Context, privilege ipmi.Privilege, suites []rmcpplus.CipherSuite,
) (rmcpplus.OpenSessionResponse, error) {
	consoleID, err := randomSessionID()
	if err != nil {
		return rmcpplus.OpenSessionResponse{}, err
	}

	s.consoleID = consoleID

	requested := privilege
	if privilege == ipmi.PrivilegeAdministrator {
		requested = ipmi.PrivilegeHighest
	}

	var lastErr error

	for _, suite := range suites {
		resp, err := s.proposeSuite(ctx, suite, requested)
		if err == nil {
			s.suite = suite

			return resp, nil
		}

		var status *rmcpplus.StatusError

		if !errors.As(err, &status) || !rejectsSuite(status.Code) {
			return rmcpplus.OpenSessionResponse{}, err
		}

		lastErr = err
	}

	return rmcpplus.OpenSessionResponse{}, lastErr
}

// proposeSuite sends one Open Session Request.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - suite: the cipher suite to propose.
//   - requested: the requested maximum privilege level.
//
// Returns:
//   - rmcpplus.OpenSessionResponse: the response.
//   - error: an [rmcpplus.StatusError] for a refusal, [ErrProtocol] for a
//     response that does not match the proposal, or an exchange failure.
func (s *Session) proposeSuite(
	ctx context.Context, suite rmcpplus.CipherSuite, requested ipmi.Privilege,
) (rmcpplus.OpenSessionResponse, error) {
	s.tag++

	req := rmcpplus.OpenSessionRequest{
		Algorithms:       suite.Algorithms,
		ConsoleSessionID: s.consoleID,
		Tag:              s.tag,
		MaxPrivilege:     requested,
	}

	var resp rmcpplus.OpenSessionResponse

	err := s.setup(ctx, rmcpplus.PayloadOpenSessionRequest, req.Marshal(), rmcpplus.PayloadOpenSessionResponse,
		func(payload []byte) bool {
			decoded, decodeErr := rmcpplus.UnmarshalOpenSessionResponse(payload)
			if decodeErr != nil || decoded.Tag != req.Tag || decoded.ConsoleSessionID != s.consoleID {
				return false
			}

			resp = decoded

			return true
		})
	if err != nil {
		return rmcpplus.OpenSessionResponse{}, fmt.Errorf("lanplus: open session with %s: %w", suite, err)
	}

	if resp.Status != rmcpplus.StatusOK {
		return rmcpplus.OpenSessionResponse{}, &rmcpplus.StatusError{
			Message: "Open Session Response",
			Code:    resp.Status,
		}
	}

	if resp.Algorithms != suite.Algorithms || resp.BMCSessionID == 0 {
		return rmcpplus.OpenSessionResponse{}, fmt.Errorf(
			"%w: BMC selected %+v with session ID %d for %s", ErrProtocol, resp.Algorithms, resp.BMCSessionID, suite,
		)
	}

	return resp, nil
}

// authenticate runs RAKP Messages 1 to 4 and installs the session keys. IPMI
// v2.0 rev 1.1 §13.20 to §13.23 and §13.31.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - cfg: the completed configuration.
//   - password: the password resolved for this login.
//   - open: the accepted Open Session Response.
//
// Returns:
//   - error: [ErrAuthentication] when an authentication code does not match,
//     an [rmcpplus.StatusError] for a refusal, or an exchange failure.
func (s *Session) authenticate(
	ctx context.Context, cfg Config, password secret.Secret, open rmcpplus.OpenSessionResponse,
) error {
	userKey, kg, err := keys(password, cfg.BMCKey)
	if err != nil {
		return err
	}

	handshake := rmcpplus.Handshake{
		Username:         cfg.Username,
		Suite:            s.suite,
		ConsoleRandom:    [rmcpplus.RandomLength]byte{},
		BMCRandom:        [rmcpplus.RandomLength]byte{},
		BMCGUID:          ipmi.GUID{},
		ConsoleSessionID: s.consoleID,
		BMCSessionID:     open.BMCSessionID,
		Role:             byte(cfg.Privilege.Level()) | rmcpplus.RoleNameOnlyLookup,
	}

	_, err = rand.Read(handshake.ConsoleRandom[:])
	if err != nil {
		return fmt.Errorf("lanplus: random number: %w", err)
	}

	rakp2, err := s.rakp1(ctx, handshake)
	if err != nil {
		return err
	}

	handshake.BMCRandom, handshake.BMCGUID = rakp2.BMCRandom, rakp2.BMCGUID

	if !hmac.Equal(rakp2.AuthCode, handshake.RAKP2AuthCode(userKey)) {
		s.rejectRAKP2(open.BMCSessionID)

		return fmt.Errorf("%w: RAKP Message 2 does not match the password for user %q", ErrAuthentication, cfg.Username)
	}

	sik := handshake.SIK(kg)

	rakp4, err := s.rakp3(ctx, open.BMCSessionID, handshake.RAKP3AuthCode(userKey))
	if err != nil {
		return err
	}

	if !hmac.Equal(rakp4.ICV, handshake.RAKP4ICV(sik)) {
		return fmt.Errorf("%w: RAKP Message 4 integrity check value does not match, check the BMC key",
			ErrAuthentication)
	}

	s.bmcID, s.guid = open.BMCSessionID, rakp2.BMCGUID
	s.keys = rmcpplus.NewSessionKeys(s.suite, sik)

	return nil
}

// rakp1 sends RAKP Message 1 and returns RAKP Message 2.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - handshake: the handshake values known so far.
//
// Returns:
//   - rmcpplus.RAKP2: the reply with a success status.
//   - error: an [rmcpplus.StatusError] for a refusal, or an exchange failure.
func (s *Session) rakp1(ctx context.Context, handshake rmcpplus.Handshake) (rmcpplus.RAKP2, error) {
	s.tag++

	payload, err := rmcpplus.RAKP1{
		Username:      handshake.Username,
		ConsoleRandom: handshake.ConsoleRandom,
		BMCSessionID:  handshake.BMCSessionID,
		Tag:           s.tag,
		Role:          handshake.Role,
	}.Marshal()
	if err != nil {
		return rmcpplus.RAKP2{}, fmt.Errorf("lanplus: %w", err)
	}

	tag := s.tag

	var reply rmcpplus.RAKP2

	err = s.setup(ctx, rmcpplus.PayloadRAKP1, payload, rmcpplus.PayloadRAKP2, func(payload []byte) bool {
		decoded, decodeErr := rmcpplus.UnmarshalRAKP2(payload)
		if decodeErr != nil || decoded.Tag != tag || decoded.ConsoleSessionID != s.consoleID {
			return false
		}

		reply = decoded

		return true
	})
	if err != nil {
		return rmcpplus.RAKP2{}, fmt.Errorf("lanplus: RAKP Message 1: %w", err)
	}

	if reply.Status != rmcpplus.StatusOK {
		return rmcpplus.RAKP2{}, &rmcpplus.StatusError{Message: "RAKP Message 2", Code: reply.Status}
	}

	return reply, nil
}

// rakp3 sends RAKP Message 3 and returns RAKP Message 4.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - bmcID: the managed system session ID.
//   - authCode: the RAKP Message 3 key exchange authentication code.
//
// Returns:
//   - rmcpplus.RAKP4: the reply with a success status.
//   - error: an [rmcpplus.StatusError] for a refusal, or an exchange failure.
func (s *Session) rakp3(ctx context.Context, bmcID uint32, authCode []byte) (rmcpplus.RAKP4, error) {
	s.tag++

	tag := s.tag

	payload := rmcpplus.RAKP3{AuthCode: authCode, BMCSessionID: bmcID, Tag: tag, Status: rmcpplus.StatusOK}.Marshal()

	var reply rmcpplus.RAKP4

	err := s.setup(ctx, rmcpplus.PayloadRAKP3, payload, rmcpplus.PayloadRAKP4, func(payload []byte) bool {
		decoded, decodeErr := rmcpplus.UnmarshalRAKP4(payload)
		if decodeErr != nil || decoded.Tag != tag || decoded.ConsoleSessionID != s.consoleID {
			return false
		}

		reply = decoded

		return true
	})
	if err != nil {
		return rmcpplus.RAKP4{}, fmt.Errorf("lanplus: RAKP Message 3: %w", err)
	}

	if reply.Status != rmcpplus.StatusOK {
		return rmcpplus.RAKP4{}, &rmcpplus.StatusError{Message: "RAKP Message 4", Code: reply.Status}
	}

	return reply, nil
}

// rejectRAKP2 tells the BMC its RAKP Message 2 failed the check. The BMC can
// then free the pending session at once instead of waiting for it to time
// out. IPMI v2.0 rev 1.1 §13.22, Table 13-13. It does not wait for a reply.
//
// Parameters:
//   - bmcID: the managed system session ID.
func (s *Session) rejectRAKP2(bmcID uint32) {
	s.tag++

	packet, err := rmcpplus.Encode(rmcpplus.Packet{
		Payload: rmcpplus.RAKP3{
			AuthCode: nil, BMCSessionID: bmcID, Tag: s.tag, Status: rmcpplus.StatusInvalidIntegrityCheck,
		}.Marshal(),
		SessionID:     0,
		Sequence:      0,
		PayloadType:   rmcpplus.PayloadRAKP3,
		Encrypted:     false,
		Authenticated: false,
	}, nil, rand.Reader)
	if err != nil {
		return
	}

	_, _ = s.transport.conn.Write(packet) //nolint:errcheck // Best effort, see above.
}

// raisePrivilege sets the configured privilege level. Every session starts at
// USER level. IPMI v2.0 rev 1.1 §22.18.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - privilege: the configured privilege level.
//
// Returns:
//   - error: [ErrPrivilege] when the BMC refuses or grants another level, or
//     a failure to exchange the request.
func (s *Session) raisePrivilege(ctx context.Context, privilege ipmi.Privilege) error {
	if privilege.Level() <= ipmi.PrivilegeUser {
		return nil
	}

	granted, err := ipmi.SetSessionPrivilege(ctx, s, privilege)
	if errors.Is(err, ipmi.ErrCompletionCode) {
		return fmt.Errorf("%w: %s: %w", ErrPrivilege, privilege, err)
	}

	if err != nil {
		return fmt.Errorf("set the session privilege to %s: %w", privilege, err)
	}

	if granted != privilege.Level() {
		return fmt.Errorf("%w: asked for %s, got %s", ErrPrivilege, privilege, granted)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.privilege = granted

	return nil
}

// setup exchanges one unauthenticated session setup message.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sendType: the payload type to send.
//   - payload: the setup message.
//   - wantType: the payload type of the reply.
//   - accept: reports whether a reply payload answers this message.
//
// Returns:
//   - error: an exchange failure.
func (s *Session) setup(
	ctx context.Context, sendType rmcpplus.PayloadType, payload []byte,
	wantType rmcpplus.PayloadType, accept func([]byte) bool,
) error {
	packet, err := rmcpplus.Encode(rmcpplus.Packet{
		Payload:       payload,
		SessionID:     0,
		Sequence:      0,
		PayloadType:   sendType,
		Encrypted:     false,
		Authenticated: false,
	}, nil, rand.Reader)
	if err != nil {
		return fmt.Errorf("lanplus: %w", err)
	}

	return s.transport.exchange(ctx, constant(packet), func(datagram []byte) bool {
		reply, decodeErr := rmcpplus.Decode(datagram, nil)
		if decodeErr != nil || reply.PayloadType != wantType {
			return false
		}

		return accept(reply.Payload)
	})
}

// keys returns the user key and the key that generates the SIK. The second
// key is the BMC key for a two-key login. It is the user key again for a
// one-key login. IPMI v2.0 rev 1.1 §13.31.
//
// Parameters:
//   - password: the user's password.
//   - bmcKey: the BMC key, or "" for a one-key login.
//
// Returns:
//   - []byte: the user key (K[UID]).
//   - []byte: KG.
//   - error: [ErrInvalidConfig] for a key longer than 20 bytes.
//
//nolint:nonamedreturns // Same-type returns need names.
func keys(password, bmcKey secret.Secret) (userKey, kg []byte, err error) {
	userKey, err = rmcpplus.UserKey(password.Reveal())
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrInvalidConfig, err)
	}

	if bmcKey.Reveal() == "" {
		return userKey, userKey, nil
	}

	kg, err = rmcpplus.UserKey(bmcKey.Reveal())
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrInvalidConfig, err)
	}

	return userKey, kg, nil
}

// constant returns a build function that sends the same packet on every
// attempt. Session setup messages are retried unchanged.
//
// Parameters:
//   - packet: the packet.
//
// Returns:
//   - func() ([]byte, error): the build function.
func constant(packet []byte) func() ([]byte, error) {
	return func() ([]byte, error) { return packet, nil }
}

// randomSessionID returns a random non-zero session ID.
//
// Returns:
//   - uint32: the session ID.
//   - error: a random source failure.
func randomSessionID() (uint32, error) {
	var buffer [4]byte

	for {
		_, err := rand.Read(buffer[:])
		if err != nil {
			return 0, fmt.Errorf("lanplus: random session ID: %w", err)
		}

		if id := binary.LittleEndian.Uint32(buffer[:]); id != 0 {
			return id, nil
		}
	}
}

// rejectsSuite reports whether an Open Session Response status means the BMC
// refused the proposed algorithms. The next cipher suite is then worth
// trying. IPMI v2.0 rev 1.1 Table 13-15.
//
// Parameters:
//   - code: the response's status.
//
// Returns:
//   - bool: true for an algorithm or cipher suite mismatch.
func rejectsSuite(code rmcpplus.StatusCode) bool {
	switch code {
	case rmcpplus.StatusInvalidAuthAlgorithm,
		rmcpplus.StatusInvalidIntegrityAlgorithm,
		rmcpplus.StatusNoMatchingAuthPayload,
		rmcpplus.StatusNoMatchingIntegrityPayload,
		rmcpplus.StatusInvalidConfidentialityAlgorithm,
		rmcpplus.StatusNoCipherSuiteMatch:
		return true
	default:
		return false
	}
}
