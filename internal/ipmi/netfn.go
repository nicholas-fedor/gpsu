// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ipmi

// NetFn is a network function code, which groups related commands.
//
// See IPMI v2.0 rev 1.1 §5.1, "Network Function Codes", Table 5-1. A request
// always carries an even network function, and its response carries the next
// odd one.
type NetFn uint8

// Network functions gpsu sends requests to. IPMI v2.0 rev 1.1 §5.1, Table 5-1.
const (
	// NetFnChassis is the chassis device request network function.
	NetFnChassis NetFn = 0x00

	// NetFnSensorEvent is the sensor and event request network function.
	NetFnSensorEvent NetFn = 0x04

	// NetFnApp is the application request network function. It carries the
	// BMC device and session commands.
	NetFnApp NetFn = 0x06

	// NetFnStorage is the non-volatile storage request network function. It
	// carries the SDR repository commands.
	NetFnStorage NetFn = 0x0A

	// NetFnGroupExtension is the group extension request network function.
	// DCMI commands use it with the DCMI group extension identifier.
	NetFnGroupExtension NetFn = 0x2C

	// NetFnOEM is the first OEM/group request network function. Dell's iDRAC
	// fan commands use it.
	NetFnOEM NetFn = 0x30
)

// responseBit is set in a response's network function. IPMI v2.0 rev 1.1 §5.1.
const responseBit NetFn = 0x01

// IsResponse reports whether n is a response network function.
//
// Returns:
//   - bool: true when the response bit is set.
func (n NetFn) IsResponse() bool {
	return n&responseBit != 0
}

// Response returns the network function a response to n carries.
//
// Returns:
//   - NetFn: n with the response bit set.
func (n NetFn) Response() NetFn {
	return n | responseBit
}
