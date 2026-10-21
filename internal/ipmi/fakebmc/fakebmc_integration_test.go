// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fakebmc_test

import (
	"crypto/rand"
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// replyTimeout is how long a raw exchange waits for an answer.
const replyTimeout = 300 * time.Millisecond

// start runs a fake BMC with one administrator until the test ends.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fakebmc.Server: the running fake BMC.
func start(t *testing.T) *fakebmc.Server {
	t.Helper()

	server, err := fakebmc.Start(fakebmc.Config{
		Handler:         nil,
		ListenAddress:   "",
		BMCKey:          "",
		Users:           []fakebmc.User{{Name: "gpsu", Password: "calvin", Privilege: ipmi.PrivilegeAdministrator}},
		Suites:          nil,
		GUID:            [rmcpplus.GUIDLength]byte{},
		DisableRMCPPlus: false,
	})
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, server.Close()) })

	return server
}

// exchange sends one raw packet and returns the reply, or nil when none comes.
//
// Parameters:
//   - t: the test.
//   - server: the fake BMC.
//   - packet: the bytes to send.
//
// Returns:
//   - []byte: the reply, or nil.
func exchange(t *testing.T, server *fakebmc.Server, packet []byte) []byte {
	t.Helper()

	var dialer net.Dialer

	conn, err := dialer.DialContext(t.Context(), "udp", server.Addr())
	require.NoError(t, err)

	defer conn.Close()

	_, err = conn.Write(packet)
	require.NoError(t, err)
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(replyTimeout)))

	buffer := make([]byte, 0, 1024)

	n, err := conn.Read(buffer[:1024])
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return nil
	}

	require.NoError(t, err)

	return buffer[:n]
}

// setupPacket wraps a session setup payload in an unauthenticated packet.
//
// Parameters:
//   - t: the test.
//   - payloadType: the payload type.
//   - payload: the payload.
//
// Returns:
//   - []byte: the packet.
func setupPacket(t *testing.T, payloadType rmcpplus.PayloadType, payload []byte) []byte {
	t.Helper()

	packet, err := rmcpplus.Encode(rmcpplus.Packet{
		Payload: payload, SessionID: 0, Sequence: 0, PayloadType: payloadType, Encrypted: false, Authenticated: false,
	}, nil, rand.Reader)
	require.NoError(t, err)

	return packet
}

// TestIgnoresGarbage covers datagrams a BMC must not answer: non-IPMI bytes,
// packets for unknown sessions, and unknown setup payload types.
func TestIgnoresGarbage(t *testing.T) {
	t.Parallel()

	server := start(t)

	unknownSession, err := rmcpplus.Encode(rmcpplus.Packet{
		Payload: []byte{1}, SessionID: 42, Sequence: 1, PayloadType: rmcpplus.PayloadIPMI,
		Encrypted: false, Authenticated: false,
	}, nil, rand.Reader)
	require.NoError(t, err)

	assert.Nil(t, exchange(t, server, []byte("not ipmi")))
	assert.Nil(t, exchange(t, server, unknownSession))
	assert.Nil(t, exchange(t, server, setupPacket(t, rmcpplus.PayloadRAKP2, []byte{1})))
	assert.Nil(t, exchange(t, server, setupPacket(t, rmcpplus.PayloadOpenSessionRequest, []byte{1})))
}

// TestV15UnknownCommand covers a pre-session request other than Get Channel
// Authentication Capabilities.
func TestV15UnknownCommand(t *testing.T) {
	t.Parallel()

	server := start(t)

	packet, err := rmcpplus.EncodeV15(ipmi.EncodeRequest(ipmi.Request{Data: nil, NetFn: ipmi.NetFnApp, Command: ipmi.CmdGetDeviceID}, 1))
	require.NoError(t, err)

	message, err := rmcpplus.DecodeV15(exchange(t, server, packet))
	require.NoError(t, err)

	_, resp, err := ipmi.DecodeResponse(message)
	require.NoError(t, err)
	assert.Equal(t, ipmi.CompletionInvalidCommand, resp.Code)
}

// TestRAKPForUnknownSession covers RAKP Messages 1 and 3 that name a session
// the BMC never opened.
func TestRAKPForUnknownSession(t *testing.T) {
	t.Parallel()

	server := start(t)

	one, err := rmcpplus.RAKP1{
		Username: "gpsu", ConsoleRandom: [rmcpplus.RandomLength]byte{}, BMCSessionID: 7, Tag: 1, Role: 0x14,
	}.Marshal()
	require.NoError(t, err)

	reply, err := rmcpplus.Decode(exchange(t, server, setupPacket(t, rmcpplus.PayloadRAKP1, one)), nil)
	require.NoError(t, err)

	two, err := rmcpplus.UnmarshalRAKP2(reply.Payload)
	require.NoError(t, err)
	assert.Equal(t, rmcpplus.StatusInvalidSessionID, two.Status)

	three := rmcpplus.RAKP3{AuthCode: nil, BMCSessionID: 7, Tag: 2, Status: rmcpplus.StatusOK}.Marshal()

	reply, err = rmcpplus.Decode(exchange(t, server, setupPacket(t, rmcpplus.PayloadRAKP3, three)), nil)
	require.NoError(t, err)

	four, err := rmcpplus.UnmarshalRAKP4(reply.Payload)
	require.NoError(t, err)
	assert.Equal(t, rmcpplus.StatusInvalidSessionID, four.Status)
}

// TestSessionCommands covers the session commands the fake BMC answers
// itself: a privilege query, a refused privilege, and Close Session for
// another session.
func TestSessionCommands(t *testing.T) {
	t.Parallel()

	server := start(t)

	session, err := lanplus.Open(t.Context(), lanplus.Config{
		Address: server.Addr(), Username: "gpsu", Password: secret.Secret("calvin"), BMCKey: "",
		CipherSuites: nil, Timeout: replyTimeout, Retries: 0, Privilege: 0,
	})
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, session.Close(t.Context())) })

	level, err := ipmi.SetSessionPrivilege(t.Context(), session, ipmi.PrivilegeHighest)
	require.NoError(t, err)
	assert.Equal(t, ipmi.PrivilegeAdministrator, level, "level 0 queries the current level")

	_, err = ipmi.SetSessionPrivilege(t.Context(), session, ipmi.PrivilegeOEM)
	require.ErrorIs(t, err, ipmi.ErrCompletionCode)

	_, err = ipmi.Do(t.Context(), session, ipmi.CloseSessionRequest(12345))
	require.ErrorIs(t, err, ipmi.ErrCompletionCode)

	_, err = ipmi.Do(t.Context(), session, ipmi.Request{Data: []byte{1}, NetFn: ipmi.NetFnApp, Command: ipmi.CmdCloseSession})
	require.ErrorIs(t, err, ipmi.ErrCompletionCode)

	_, err = ipmi.Do(t.Context(), session, ipmi.Request{Data: nil, NetFn: ipmi.NetFnApp, Command: ipmi.CmdSetSessionPrivilege})
	require.ErrorIs(t, err, ipmi.ErrCompletionCode)

	resp, err := session.Send(t.Context(), ipmi.Request{Data: nil, NetFn: ipmi.NetFnChassis, Command: 0x01})
	require.NoError(t, err)
	assert.Equal(t, ipmi.CompletionInvalidCommand, resp.Code, "the default handler rejects other commands")
	assert.Equal(t, 1, server.ActiveSessions())
}

// TestListenFailure covers an address that cannot be bound.
func TestListenFailure(t *testing.T) {
	t.Parallel()

	_, err := fakebmc.Start(fakebmc.Config{
		Handler: nil, ListenAddress: "not an address", BMCKey: "", Users: nil, Suites: nil,
		GUID: [rmcpplus.GUIDLength]byte{}, DisableRMCPPlus: false,
	})
	require.Error(t, err)
}
