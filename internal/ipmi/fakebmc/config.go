// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fakebmc

import (
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
)

// User is a BMC account.
type User struct {
	// Name is the user name.
	Name string

	// Password is the user's password of up to 20 bytes.
	Password string

	// Privilege is the highest privilege level the user may reach.
	Privilege ipmi.Privilege
}

// Sensor is one sensor of the fake BMC: its Full Sensor Record and its
// current reading.
type Sensor struct {
	// Record is the sensor's Full Sensor Record.
	Record sdr.FullSensor

	// Raw is the raw reading Get Sensor Reading returns.
	Raw uint8

	// Unavailable marks the reading as unavailable.
	Unavailable bool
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

	// BMCKey is the BMC key KG. Empty means a one-key login with each user's
	// password.
	BMCKey string

	// Users are the accounts that can log in.
	Users []User

	// Suites are the cipher suites offered. Empty means suites 3 and 17.
	Suites []rmcpplus.CipherSuite

	// Power is the DCMI power reading. Nil means the BMC does not support
	// DCMI.
	Power *dcmi.PowerReading

	// Sensors are the sensors the SDR repository describes and Get Sensor
	// Reading answers for.
	Sensors []Sensor

	// Records are more SDRs of any type. They follow the sensors' records.
	Records [][]byte

	// MaxSDRRead is the most bytes one Get SDR returns. A larger request gets
	// [ipmi.CompletionCannotReturnBytes]. Zero means no limit.
	MaxSDRRead int

	// ReservationCancels is how many partial Get SDR reads find their
	// reservation canceled. A BMC does this when the repository changes
	// during a walk.
	ReservationCancels int

	// GUID is the managed system GUID sent in RAKP Message 2.
	GUID ipmi.GUID

	// DisableRMCPPlus makes the channel report IPMI v1.5 support only.
	DisableRMCPPlus bool

	// RejectDellCommands makes Dell's OEM commands fail with "invalid
	// command". iDRAC9 firmware from 3.30.30.30 onward is reported to do so.
	RejectDellCommands bool
}

// DeviceIDResponse is the Get Device ID data [DefaultHandler] returns. It is
// shaped like an iDRAC8 on firmware 2.86. IPMI v2.0 rev 1.1 §20.1, Table 20-2.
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
		return ipmi.Response{Data: DeviceIDResponse, GUID: ipmi.GUID{}, Code: ipmi.CompletionOK}
	}

	return ipmi.Response{Data: nil, GUID: ipmi.GUID{}, Code: ipmi.CompletionInvalidCommand}
}
