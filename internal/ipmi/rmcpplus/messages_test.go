// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rmcpplus

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// TestOpenSessionRequestGolden covers the request byte for byte for suite 17.
// It holds the tag, privilege, reserved byte, and console session ID. The
// three 8-byte algorithm payloads follow. IPMI v2.0 rev 1.1 §13.17, Table 13-9.
func TestOpenSessionRequestGolden(t *testing.T) {
	t.Parallel()

	req := OpenSessionRequest{
		Algorithms:       Suite17.Algorithms,
		ConsoleSessionID: 0x11223344,
		Tag:              0x07,
		MaxPrivilege:     ipmi.PrivilegeAdministrator,
	}

	assert.Equal(t, []byte{
		0x07, 0x04, 0x00, 0x00, 0x44, 0x33, 0x22, 0x11,
		0x00, 0x00, 0x00, 0x08, 0x03, 0x00, 0x00, 0x00,
		0x01, 0x00, 0x00, 0x08, 0x04, 0x00, 0x00, 0x00,
		0x02, 0x00, 0x00, 0x08, 0x01, 0x00, 0x00, 0x00,
	}, req.Marshal())

	decoded, err := UnmarshalOpenSessionRequest(req.Marshal())
	require.NoError(t, err)
	assert.Equal(t, req, decoded)
}

// TestOpenSessionResponse covers a success and the short error form of Table
// 13-10.
func TestOpenSessionResponse(t *testing.T) {
	t.Parallel()

	ok := OpenSessionResponse{
		Algorithms:       Suite3.Algorithms,
		ConsoleSessionID: 1,
		BMCSessionID:     2,
		Tag:              3,
		Status:           StatusOK,
		MaxPrivilege:     ipmi.PrivilegeAdministrator,
	}

	decoded, err := UnmarshalOpenSessionResponse(ok.Marshal())
	require.NoError(t, err)
	assert.Equal(t, ok, decoded)

	failed := OpenSessionResponse{
		Algorithms:       Algorithms{Auth: 0, Integrity: 0, Confidentiality: 0},
		ConsoleSessionID: 1,
		BMCSessionID:     0,
		Tag:              3,
		Status:           StatusNoCipherSuiteMatch,
		MaxPrivilege:     ipmi.PrivilegeHighest,
	}

	assert.Len(t, failed.Marshal(), openResponseErrorLength)

	decoded, err = UnmarshalOpenSessionResponse(failed.Marshal())
	require.NoError(t, err)
	assert.Equal(t, failed, decoded)
}

// TestRAKPRoundTrips covers all four RAKP messages in both directions.
func TestRAKPRoundTrips(t *testing.T) {
	t.Parallel()

	handshake := vectorHandshake(Suite17)

	one := RAKP1{
		Username:      "gpsu",
		ConsoleRandom: handshake.ConsoleRandom,
		BMCSessionID:  handshake.BMCSessionID,
		Tag:           1,
		Role:          RoleNameOnlyLookup | byte(ipmi.PrivilegeAdministrator),
	}
	wire, err := one.Marshal()
	require.NoError(t, err)

	gotOne, err := UnmarshalRAKP1(wire)
	require.NoError(t, err)
	assert.Equal(t, one, gotOne)

	two := RAKP2{
		AuthCode:         []byte{0xAA, 0xBB},
		BMCRandom:        handshake.BMCRandom,
		BMCGUID:          handshake.BMCGUID,
		ConsoleSessionID: handshake.ConsoleSessionID,
		Tag:              1,
		Status:           StatusOK,
	}
	gotTwo, err := UnmarshalRAKP2(two.Marshal())
	require.NoError(t, err)
	assert.Equal(t, two, gotTwo)

	three := RAKP3{AuthCode: []byte{0xCC}, BMCSessionID: handshake.BMCSessionID, Tag: 2, Status: StatusOK}
	gotThree, err := UnmarshalRAKP3(three.Marshal())
	require.NoError(t, err)
	assert.Equal(t, three, gotThree)

	four := RAKP4{ICV: []byte{0xDD}, ConsoleSessionID: handshake.ConsoleSessionID, Tag: 2, Status: StatusOK}
	gotFour, err := UnmarshalRAKP4(four.Marshal())
	require.NoError(t, err)
	assert.Equal(t, four, gotFour)
}

// TestRAKP2Error covers the short error form. It carries no random number or
// authentication code.
func TestRAKP2Error(t *testing.T) {
	t.Parallel()

	failed := RAKP2{
		AuthCode:         nil,
		BMCRandom:        [RandomLength]byte{},
		BMCGUID:          [GUIDLength]byte{},
		ConsoleSessionID: 9,
		Tag:              4,
		Status:           StatusUnauthorizedName,
	}

	assert.Len(t, failed.Marshal(), rakpHeaderLength)

	decoded, err := UnmarshalRAKP2(failed.Marshal())
	require.NoError(t, err)
	assert.Equal(t, failed, decoded)
}

// TestSetupMessagesRejectMalformed covers lengths and fields the parsers must
// refuse. A hostile network can send anything.
func TestSetupMessagesRejectMalformed(t *testing.T) {
	t.Parallel()

	_, err := RAKP1{
		Username: strings.Repeat("u", MaxUsernameLength+1), ConsoleRandom: [RandomLength]byte{},
		BMCSessionID: 0, Tag: 0, Role: 0,
	}.Marshal()
	require.ErrorIs(t, err, ErrMalformedPacket)

	request := OpenSessionRequest{
		Algorithms: Suite3.Algorithms, ConsoleSessionID: 1, Tag: 1, MaxPrivilege: ipmi.PrivilegeAdministrator,
	}.Marshal()
	wildcard := append([]byte(nil), request...)
	wildcard[openRequestProposals+proposalLengthOffset] = 0

	okResponse := OpenSessionResponse{
		Algorithms: Suite3.Algorithms, ConsoleSessionID: 1, BMCSessionID: 2, Tag: 1, Status: StatusOK,
		MaxPrivilege: ipmi.PrivilegeAdministrator,
	}.Marshal()
	swapped := append([]byte(nil), okResponse...)
	swapped[openResponseProposals] = proposalTypeIntegrity

	oneWire, err := RAKP1{
		Username: "gpsu", ConsoleRandom: [RandomLength]byte{}, BMCSessionID: 0, Tag: 0, Role: 0,
	}.Marshal()
	require.NoError(t, err)

	tests := map[string]func() error{
		"short open request":   func() error { _, err := UnmarshalOpenSessionRequest(request[:31]); return err },
		"wildcard proposal":    func() error { _, err := UnmarshalOpenSessionRequest(wildcard); return err },
		"short open response":  func() error { _, err := UnmarshalOpenSessionResponse(okResponse[:7]); return err },
		"truncated success":    func() error { _, err := UnmarshalOpenSessionResponse(okResponse[:20]); return err },
		"misordered proposals": func() error { _, err := UnmarshalOpenSessionResponse(swapped); return err },
		"short RAKP1":          func() error { _, err := UnmarshalRAKP1(oneWire[:20]); return err },
		"RAKP1 name length":    func() error { _, err := UnmarshalRAKP1(oneWire[:len(oneWire)-1]); return err },
		"short RAKP2":          func() error { _, err := UnmarshalRAKP2([]byte{1, 0}); return err },
		"truncated RAKP2":      func() error { _, err := UnmarshalRAKP2(make([]byte, 20)); return err },
		"short RAKP3":          func() error { _, err := UnmarshalRAKP3([]byte{1}); return err },
		"short RAKP4":          func() error { _, err := UnmarshalRAKP4([]byte{1}); return err },
	}

	for name, parse := range tests {
		require.ErrorIs(t, parse(), ErrMalformedPacket, name)
	}
}

// TestStatus covers status descriptions and error matching.
func TestStatus(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "invalid integrity check value (0x0F)", StatusInvalidIntegrityCheck.String())
	assert.Equal(t, "reserved status (0x13)", StatusCode(0x13).String())

	err := &StatusError{Message: "RAKP Message 2", Code: StatusUnauthorizedName}
	require.ErrorIs(t, err, ErrStatus)
	assert.Equal(t, "rmcpplus: RAKP Message 2: unauthorized name (0x0D)", err.Error())
	assert.Equal(t, "cipher suite 17", Suite17.String())
}
