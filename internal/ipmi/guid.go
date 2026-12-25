// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ipmi

import "bytes"

// GUID is the managed system GUID a BMC sends when a session opens. It stays the
// same for the life of the system. It is one opaque number. Never depend on a field in
// it. IPMI v2.0 rev 1.1 §22.14. A Dell one holds the service tag. Never log it.
type GUID [16]byte

// unset is the byte that fills the UUID of a system that has none yet. The other such
// value is zeros. SMBIOS 3.10.0 §7.2.1.
const unset = 0xFF

// Differs reports whether two GUIDs belong to different systems. A BMC without a GUID
// sends zeros or a run of FFh. Such a value identifies no system.
//
// Parameters:
//   - other: the other GUID.
//
// Returns:
//   - bool: false for equal GUIDs and when either one identifies no system.
func (g GUID) Differs(other GUID) bool {
	return g != other && g.identifies() && other.identifies()
}

// Or returns the GUID, or another one when it identifies no system.
//
// Parameters:
//   - other: the other GUID.
//
// Returns:
//   - GUID: the first of the two that identifies a system. It is the other one when
//     neither does.
func (g GUID) Or(other GUID) GUID {
	if g.identifies() {
		return g
	}

	return other
}

// Same reports whether two GUIDs belong to one system.
//
// Parameters:
//   - other: the other GUID.
//
// Returns:
//   - bool: false for different GUIDs and for values that identify no system.
func (g GUID) Same(other GUID) bool {
	return g == other && g.identifies()
}

// identifies reports whether the GUID names a system.
//
// Returns:
//   - bool: false for zeros and for a run of FFh.
func (g GUID) identifies() bool {
	return g != GUID{} && bytes.Count(g[:], []byte{unset}) != len(g)
}
