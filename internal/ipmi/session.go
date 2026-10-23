// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ipmi

import (
	"context"
	"encoding/binary"
	"fmt"
)

// AuthCapabilities is the response to Get Channel Authentication Capabilities.
//
// See IPMI v2.0 rev 1.1 §22.13, Table 22-15.
type AuthCapabilities struct {
	// OEMID is the IANA number of the OEM authentication type, or zero.
	OEMID uint32

	// Channel is the channel the capabilities describe.
	Channel uint8

	// AuthTypes is the bit field of IPMI v1.5 authentication types.
	AuthTypes uint8

	// OEMAuxiliary is the OEM authentication type's auxiliary data.
	OEMAuxiliary uint8

	// Extended reports whether the IPMI v2.0 extended fields are valid.
	Extended bool

	// KGSet reports a non-default BMC key (KG). When it is false the user's
	// password key is used in its place.
	KGSet bool

	// SupportsV20 reports that the channel accepts IPMI v2.0 (RMCP+)
	// connections.
	SupportsV20 bool

	// SupportsV15 reports that the channel accepts IPMI v1.5 connections.
	SupportsV15 bool
}

// Application commands that manage sessions. IPMI v2.0 rev 1.1 Table G-1.
const (
	// CmdGetChannelAuthCapabilities is Get Channel Authentication
	// Capabilities. IPMI v2.0 rev 1.1 §22.13.
	CmdGetChannelAuthCapabilities uint8 = 0x38

	// CmdSetSessionPrivilege is Set Session Privilege Level. IPMI v2.0 rev 1.1
	// §22.18.
	CmdSetSessionPrivilege uint8 = 0x3B

	// CmdCloseSession is Close Session. IPMI v2.0 rev 1.1 §22.19.
	CmdCloseSession uint8 = 0x3C
)

// Get Channel Authentication Capabilities fields. IPMI v2.0 rev 1.1 §22.13,
// Table 22-15.
const (
	// ChannelCurrent asks about the channel the request arrived on.
	ChannelCurrent uint8 = 0x0E

	// channelExtendedBit asks for the IPMI v2.0 extended data.
	channelExtendedBit uint8 = 0x80

	// authCapsLength is the response length without the completion code.
	authCapsLength = 8

	// authExtendedBit marks IPMI v2.0 extended capabilities.
	authExtendedBit = 0x80

	// authTypeMask keeps the IPMI v1.5 authentication type bits.
	authTypeMask = 0x3F

	// kgSetBit marks a BMC key that is not the default.
	kgSetBit = 0x20

	// supportsV20Bit marks a channel that accepts IPMI v2.0 connections.
	supportsV20Bit = 0x02

	// supportsV15Bit marks a channel that accepts IPMI v1.5 connections.
	supportsV15Bit = 0x01
)

// GetChannelAuthCapabilitiesRequest returns the request for the current
// channel's authentication capabilities at the given privilege level. It also
// asks for the IPMI v2.0 extended data.
//
// Parameters:
//   - privilege: the requested maximum privilege level.
//
// Returns:
//   - Request: the request.
func GetChannelAuthCapabilitiesRequest(privilege Privilege) Request {
	return Request{
		Data:    []byte{channelExtendedBit | ChannelCurrent, byte(privilege.Level())},
		NetFn:   NetFnApp,
		Command: CmdGetChannelAuthCapabilities,
	}
}

// ParseAuthCapabilities parses Get Channel Authentication Capabilities
// response data.
//
// Parameters:
//   - data: the response data after the completion code.
//
// Returns:
//   - AuthCapabilities: the parsed fields.
//   - error: [ErrMalformedMessage] for a short response.
func ParseAuthCapabilities(data []byte) (AuthCapabilities, error) {
	if len(data) < authCapsLength {
		return AuthCapabilities{}, fmt.Errorf("%w: authentication capabilities are %d bytes, want %d",
			ErrMalformedMessage, len(data), authCapsLength)
	}

	extended := data[1]&authExtendedBit != 0

	return AuthCapabilities{
		OEMID:        littleEndian24(data[4:7]),
		Channel:      data[0],
		AuthTypes:    data[1] & authTypeMask,
		OEMAuxiliary: data[7],
		Extended:     extended,
		KGSet:        extended && data[2]&kgSetBit != 0,
		SupportsV20:  extended && data[3]&supportsV20Bit != 0,
		SupportsV15:  !extended || data[3]&supportsV15Bit != 0,
	}, nil
}

// SetSessionPrivilege raises the session to the given privilege level.
//
// An RMCP+ session starts at the USER level. A session that sends
// administrator commands raises itself first. IPMI v2.0 rev 1.1 §22.18,
// Table 22-24.
//
// Parameters:
//   - ctx: cancellation and deadline for the exchange.
//   - sender: the session that carries the request.
//   - privilege: the level to set.
//
// Returns:
//   - Privilege: the level the BMC reports as now in effect.
//   - error: a send or completion code error, or [ErrMalformedMessage] for an
//     empty response.
func SetSessionPrivilege(ctx context.Context, sender Sender, privilege Privilege) (Privilege, error) {
	data, err := Do(ctx, sender, Request{
		Data:    []byte{byte(privilege.Level())},
		NetFn:   NetFnApp,
		Command: CmdSetSessionPrivilege,
	})
	if err != nil {
		return 0, err
	}

	if len(data) == 0 {
		return 0, fmt.Errorf("%w: empty Set Session Privilege Level response", ErrMalformedMessage)
	}

	return Privilege(data[0]).Level(), nil
}

// CloseSessionRequest returns the request that closes a session.
//
// IPMI v2.0 rev 1.1 §22.19: the request carries the BMC's session ID with the
// least significant byte first.
//
// Parameters:
//   - sessionID: the managed system session ID to close.
//
// Returns:
//   - Request: the request.
func CloseSessionRequest(sessionID uint32) Request {
	return Request{
		Data:    binary.LittleEndian.AppendUint32(nil, sessionID),
		NetFn:   NetFnApp,
		Command: CmdCloseSession,
	}
}
