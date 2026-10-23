// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ipmi

import "fmt"

// Privilege is a session privilege level. It is also called a role.
//
// See IPMI v2.0 rev 1.1 §6.8, "Channel Privilege Levels", and the privilege
// fields of Table 13-9 and Table 13-11.
type Privilege uint8

// Privilege levels. IPMI v2.0 rev 1.1 §13.17, Table 13-9.
const (
	// PrivilegeHighest asks the BMC for the highest level that matches the
	// proposed algorithms. It is only valid in an Open Session Request.
	PrivilegeHighest Privilege = 0x00

	// PrivilegeCallback is the CALLBACK level.
	PrivilegeCallback Privilege = 0x01

	// PrivilegeUser is the USER level.
	PrivilegeUser Privilege = 0x02

	// PrivilegeOperator is the OPERATOR level.
	PrivilegeOperator Privilege = 0x03

	// PrivilegeAdministrator is the ADMINISTRATOR level. Dell's raw fan
	// commands need it.
	PrivilegeAdministrator Privilege = 0x04

	// PrivilegeOEM is the OEM Proprietary level.
	PrivilegeOEM Privilege = 0x05
)

// privilegeMask keeps the 4-bit privilege field of a role byte. IPMI v2.0 rev
// 1.1 §13.20, Table 13-11.
const privilegeMask uint8 = 0x0F

// privilegeNames names each privilege level.
var privilegeNames = map[Privilege]string{
	PrivilegeHighest:       "highest",
	PrivilegeCallback:      "callback",
	PrivilegeUser:          "user",
	PrivilegeOperator:      "operator",
	PrivilegeAdministrator: "administrator",
	PrivilegeOEM:           "oem",
}

// Level returns the privilege level held in the low 4 bits of a role byte.
//
// Returns:
//   - Privilege: p without its reserved and lookup bits.
func (p Privilege) Level() Privilege {
	return Privilege(uint8(p) & privilegeMask)
}

// String names the privilege level.
//
// Returns:
//   - string: the level's name, or its value when it is reserved.
func (p Privilege) String() string {
	if name, ok := privilegeNames[p.Level()]; ok {
		return name
	}

	return fmt.Sprintf("reserved privilege 0x%02X", uint8(p))
}
