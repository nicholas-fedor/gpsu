// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fakebmc

import (
	"crypto/rand"
	"encoding/binary"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
)

// Set Session Privilege Level completion code. IPMI v2.0 rev 1.1 §22.18,
// Table 22-24.
const completionPrivilegeUnavailable ipmi.CompletionCode = 0x81

// sessionIDLength is the length of the Close Session request data. IPMI v2.0
// rev 1.1 §22.19.
const sessionIDLength = 4

// handleSession answers an IPMI request inside an active session.
//
// Only authenticated and encrypted packets are accepted. The negotiated suites
// require both.
//
// Parameters:
//   - id: the packet's session ID.
//   - datagram: the received packet.
//
// Returns:
//   - []byte: the reply packet, or nil.
func (s *Server) handleSession(id uint32, datagram []byte) []byte {
	sess := s.sessions[id]
	if sess == nil || sess.keys == nil {
		return nil
	}

	packet, err := rmcpplus.Decode(datagram, sess.keys)
	if err != nil || !packet.Authenticated || !packet.Encrypted || packet.PayloadType != rmcpplus.PayloadIPMI {
		return nil
	}

	header, req, err := ipmi.DecodeRequest(packet.Payload)
	if err != nil {
		return nil
	}

	resp := s.respond(id, sess, req)

	sess.sequence++

	reply, err := rmcpplus.Encode(rmcpplus.Packet{
		Payload:       ipmi.EncodeResponse(header, resp),
		SessionID:     sess.handshake.ConsoleSessionID,
		Sequence:      sess.sequence,
		PayloadType:   rmcpplus.PayloadIPMI,
		Encrypted:     true,
		Authenticated: true,
	}, sess.keys, rand.Reader)
	if err != nil {
		return nil
	}

	return reply
}

// respond handles the session commands itself and passes everything else to
// the handler.
//
// Parameters:
//   - id: the managed system session ID.
//   - sess: the session.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response.
func (s *Server) respond(id uint32, sess *session, req ipmi.Request) ipmi.Response {
	if req.NetFn == ipmi.NetFnApp {
		switch req.Command {
		case ipmi.CmdSetSessionPrivilege:
			return setPrivilege(sess, req.Data)
		case ipmi.CmdCloseSession:
			return s.closeSession(id, req.Data)
		default:
		}
	}

	if req.NetFn == ipmi.NetFnOEM {
		return s.dell(req, sess.privilege)
	}

	if resp, ok := s.builtin(req); ok {
		return resp
	}

	s.handled = append(s.handled, req)

	return s.cfg.Handler(req, sess.privilege)
}

// closeSession ends a session. IPMI v2.0 rev 1.1 §22.19.
//
// Parameters:
//   - id: the session the request arrived in.
//   - data: the request data that holds the session ID to close.
//
// Returns:
//   - ipmi.Response: the response.
func (s *Server) closeSession(id uint32, data []byte) ipmi.Response {
	if len(data) < sessionIDLength {
		return ipmi.Response{Data: nil, GUID: ipmi.GUID{}, Code: ipmi.CompletionRequestLengthInvalid}
	}

	target := binary.LittleEndian.Uint32(data)
	if _, ok := s.sessions[target]; !ok || target != id {
		return ipmi.Response{Data: nil, GUID: ipmi.GUID{}, Code: ipmi.CompletionInvalidDataField}
	}

	delete(s.sessions, target)

	return ipmi.Response{Data: nil, GUID: ipmi.GUID{}, Code: ipmi.CompletionOK}
}

// setPrivilege changes the session's privilege level. The level is at most
// the lower of the user's limit and the session's maximum. IPMI v2.0 rev 1.1
// §22.18.
//
// Parameters:
//   - sess: the session.
//   - data: the request data that holds the requested level.
//
// Returns:
//   - ipmi.Response: the response with the level now in effect.
func setPrivilege(sess *session, data []byte) ipmi.Response {
	if len(data) == 0 {
		return ipmi.Response{Data: nil, GUID: ipmi.GUID{}, Code: ipmi.CompletionRequestLengthInvalid}
	}

	requested := ipmi.Privilege(data[0]).Level()
	if requested != ipmi.PrivilegeHighest {
		if requested > min(sess.user.Privilege, sess.maxPrivilege) {
			return ipmi.Response{Data: nil, GUID: ipmi.GUID{}, Code: completionPrivilegeUnavailable}
		}

		sess.privilege = requested
	}

	return ipmi.Response{Data: []byte{byte(sess.privilege)}, GUID: ipmi.GUID{}, Code: ipmi.CompletionOK}
}
