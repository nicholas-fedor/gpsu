// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fakebmc

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/binary"
	"slices"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
)

// handleSetup answers an RMCP+ session setup message. IPMI v2.0 rev 1.1
// §13.17 to §13.23.
//
// Parameters:
//   - datagram: an unauthenticated RMCP+ packet with session ID zero.
//
// Returns:
//   - []byte: the reply packet, or nil.
func (s *Server) handleSetup(datagram []byte) []byte {
	packet, err := rmcpplus.Decode(datagram, nil)
	if err != nil {
		return nil
	}

	var (
		replyType rmcpplus.PayloadType
		reply     []byte
	)

	switch packet.PayloadType {
	case rmcpplus.PayloadOpenSessionRequest:
		replyType, reply = rmcpplus.PayloadOpenSessionResponse, s.openSession(packet.Payload)
	case rmcpplus.PayloadRAKP1:
		replyType, reply = rmcpplus.PayloadRAKP2, s.rakp1(packet.Payload)
	case rmcpplus.PayloadRAKP3:
		replyType, reply = rmcpplus.PayloadRAKP4, s.rakp3(packet.Payload)
	default:
		return nil
	}

	if reply == nil {
		return nil
	}

	out, err := rmcpplus.Encode(rmcpplus.Packet{
		Payload:       reply,
		SessionID:     0,
		Sequence:      0,
		PayloadType:   replyType,
		Encrypted:     false,
		Authenticated: false,
	}, nil, rand.Reader)
	if err != nil {
		return nil
	}

	return out
}

// openSession answers an Open Session Request. IPMI v2.0 rev 1.1 §13.17 and
// §13.18.
//
// Parameters:
//   - payload: the request payload.
//
// Returns:
//   - []byte: the Open Session Response payload, or nil.
func (s *Server) openSession(payload []byte) []byte {
	req, err := rmcpplus.UnmarshalOpenSessionRequest(payload)
	if err != nil {
		return nil
	}

	resp := rmcpplus.OpenSessionResponse{
		Algorithms:       req.Algorithms,
		ConsoleSessionID: req.ConsoleSessionID,
		BMCSessionID:     0,
		Tag:              req.Tag,
		Status:           rmcpplus.StatusOK,
		MaxPrivilege:     req.MaxPrivilege,
	}

	suite, err := rmcpplus.LookupAlgorithms(req.Algorithms)
	if err != nil || !slices.Contains(s.cfg.Suites, suite) {
		resp.Status = rmcpplus.StatusNoCipherSuiteMatch

		return resp.Marshal()
	}

	if resp.MaxPrivilege == ipmi.PrivilegeHighest {
		resp.MaxPrivilege = ipmi.PrivilegeAdministrator
	}

	resp.BMCSessionID = s.newSessionID()
	s.sessions[resp.BMCSessionID] = &session{
		keys: nil,
		user: nil,
		handshake: rmcpplus.Handshake{
			Username:         "",
			Suite:            suite,
			ConsoleRandom:    [rmcpplus.RandomLength]byte{},
			BMCRandom:        [rmcpplus.RandomLength]byte{},
			BMCGUID:          s.cfg.GUID,
			ConsoleSessionID: req.ConsoleSessionID,
			BMCSessionID:     resp.BMCSessionID,
			Role:             0,
		},
		sequence:     0,
		maxPrivilege: resp.MaxPrivilege,
		privilege:    ipmi.PrivilegeUser,
	}

	return resp.Marshal()
}

// rakp1 answers RAKP Message 1 with RAKP Message 2. IPMI v2.0 rev 1.1 §13.20
// and §13.21.
//
// Parameters:
//   - payload: the RAKP Message 1 payload.
//
// Returns:
//   - []byte: the RAKP Message 2 payload, or nil.
func (s *Server) rakp1(payload []byte) []byte {
	msg, err := rmcpplus.UnmarshalRAKP1(payload)
	if err != nil {
		return nil
	}

	reply := rmcpplus.RAKP2{
		AuthCode:         nil,
		BMCRandom:        [rmcpplus.RandomLength]byte{},
		BMCGUID:          s.cfg.GUID,
		ConsoleSessionID: 0,
		Tag:              msg.Tag,
		Status:           rmcpplus.StatusOK,
	}

	sess := s.sessions[msg.BMCSessionID]
	if sess == nil || sess.keys != nil {
		reply.Status = rmcpplus.StatusInvalidSessionID

		return reply.Marshal()
	}

	reply.ConsoleSessionID = sess.handshake.ConsoleSessionID

	user := s.lookupUser(msg.Username)
	if user == nil {
		reply.Status = rmcpplus.StatusUnauthorizedName

		return reply.Marshal()
	}

	_, _ = rand.Read(reply.BMCRandom[:])

	sess.user = user
	sess.handshake.Username = msg.Username
	sess.handshake.Role = msg.Role
	sess.handshake.ConsoleRandom = msg.ConsoleRandom
	sess.handshake.BMCRandom = reply.BMCRandom

	userKey, err := rmcpplus.UserKey(user.Password)
	if err != nil {
		return nil
	}

	reply.AuthCode = sess.handshake.RAKP2AuthCode(userKey)

	return reply.Marshal()
}

// rakp3 answers RAKP Message 3 with RAKP Message 4 and activates the session.
// IPMI v2.0 rev 1.1 §13.22 and §13.23.
//
// Parameters:
//   - payload: the RAKP Message 3 payload.
//
// Returns:
//   - []byte: the RAKP Message 4 payload, or nil.
func (s *Server) rakp3(payload []byte) []byte {
	msg, err := rmcpplus.UnmarshalRAKP3(payload)
	if err != nil {
		return nil
	}

	sess := s.sessions[msg.BMCSessionID]
	if sess == nil || sess.user == nil || sess.keys != nil {
		return rmcpplus.RAKP4{
			ICV: nil, ConsoleSessionID: 0, Tag: msg.Tag, Status: rmcpplus.StatusInvalidSessionID,
		}.Marshal()
	}

	reply := rmcpplus.RAKP4{
		ICV: nil, ConsoleSessionID: sess.handshake.ConsoleSessionID, Tag: msg.Tag, Status: rmcpplus.StatusOK,
	}

	userKey, err := rmcpplus.UserKey(sess.user.Password)
	if err != nil {
		return nil
	}

	if msg.Status != rmcpplus.StatusOK || !hmac.Equal(msg.AuthCode, sess.handshake.RAKP3AuthCode(userKey)) {
		delete(s.sessions, msg.BMCSessionID)

		reply.Status = rmcpplus.StatusInvalidIntegrityCheck

		return reply.Marshal()
	}

	kg := userKey
	if s.cfg.BMCKey != "" {
		kg, err = rmcpplus.UserKey(s.cfg.BMCKey)
		if err != nil {
			return nil
		}
	}

	sik := sess.handshake.SIK(kg)

	sess.keys = rmcpplus.NewSessionKeys(sess.handshake.Suite, sik)
	s.opened++

	reply.ICV = sess.handshake.RAKP4ICV(sik)

	return reply.Marshal()
}

// lookupUser finds an account by name.
//
// Parameters:
//   - name: the user name.
//
// Returns:
//   - *User: the account, or nil.
func (s *Server) lookupUser(name string) *User {
	for i := range s.cfg.Users {
		if s.cfg.Users[i].Name == name {
			return &s.cfg.Users[i]
		}
	}

	return nil
}

// newSessionID returns an unused, non-zero managed system session ID.
//
// Returns:
//   - uint32: the session ID.
func (s *Server) newSessionID() uint32 {
	var buffer [4]byte

	for {
		_, _ = rand.Read(buffer[:])

		id := binary.LittleEndian.Uint32(buffer[:])
		if _, taken := s.sessions[id]; id != 0 && !taken {
			return id
		}
	}
}
