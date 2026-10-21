// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package dell holds the Dell iDRAC OEM commands gpsu sends: switching fan
// control between the iDRAC and manual, setting the manual fan speed, and the
// cooling response to third-party PCIe cards.
//
// Dell does not publish these commands. Their bytes are the ones documented
// by PowerEdge-shutup (https://github.com/White-Raven/PowerEdge-shutup) and
// PowerEdge-IPMItools (https://github.com/White-Raven/PowerEdge-IPMItools),
// and long used with iDRAC7 and iDRAC8. iDRAC9 firmware from 3.30.30.30 onward
// is reported to reject the fan commands, which then fail with a completion
// code rather than appear to succeed.
//
// The iDRAC accepts them only in a session at the Administrator privilege
// level.
package dell
