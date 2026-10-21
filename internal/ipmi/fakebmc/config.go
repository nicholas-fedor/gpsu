// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fakebmc

import (
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
)

// User is a BMC account.
type User struct {
	// Name is the user name.
	Name string

	// Password is the user's password, up to 20 bytes.
	Password string

	// Privilege is the highest privilege level the user may reach.
	Privilege ipmi.Privilege
}

// Handler answers a request the fake BMC does not handle itself.
//
// Parameters:
//   - req: the request.
//   - privilege: the session's current privilege level.
//
// Returns:
//   - ipmi.Response: the response to send.
type Handler func(req ipmi.Request, privilege ipmi.Privilege) ipmi.Response

// Config describes a fake BMC.
type Config struct {
	// Handler answers requests. Nil means [DefaultHandler].
	Handler Handler

	// ListenAddress is the UDP address to listen on. Empty means an ephemeral
	// port on 127.0.0.1.
	ListenAddress string

	// BMCKey is the BMC key, KG. Empty means a one-key login with each user's
	// password.
	BMCKey string

	// Users are the accounts that can log in.
	Users []User

	// Suites are the cipher suites offered. Empty means suites 3 and 17.
	Suites []rmcpplus.CipherSuite

	// GUID is the managed system GUID sent in RAKP Message 2.
	GUID [rmcpplus.GUIDLength]byte

	// DisableRMCPPlus makes the channel report IPMI v1.5 support only.
	DisableRMCPPlus bool
}

// DeviceIDResponse is the Get Device ID data [DefaultHandler] returns, shaped
// like an iDRAC8 on firmware 2.86. IPMI v2.0 rev 1.1 §20.1, Table 20-2.
var DeviceIDResponse = []byte{
	0x20, 0x81, 0x02, 0x86, 0x02, 0xBF, 0xA2, 0x02, 0x00, 0x00, 0x01,
	0x00, 0x1E, 0x00, 0x00,
}

// DefaultHandler answers Get Device ID with [DeviceIDResponse] and every other
// request with [ipmi.CompletionInvalidCommand].
//
// Parameters:
//   - req: the request.
//   - privilege: unused.
//
// Returns:
//   - ipmi.Response: the response.
func DefaultHandler(req ipmi.Request, _ ipmi.Privilege) ipmi.Response {
	if req.NetFn == ipmi.NetFnApp && req.Command == ipmi.CmdGetDeviceID {
		return ipmi.Response{Data: DeviceIDResponse, Code: ipmi.CompletionOK}
	}

	return ipmi.Response{Data: nil, Code: ipmi.CompletionInvalidCommand}
}
