// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package dell holds the Dell iDRAC OEM commands gpsu sends.
//
// The commands switch fan control between the iDRAC and manual. They set the
// manual fan speed. They also read and change the cooling response to
// third-party PCIe cards.
//
// Dell does not publish these commands. Their bytes are the ones long used
// with iDRAC7 and iDRAC8. iDRAC9 firmware from 3.30.30.30 onward is reported
// to reject the fan commands. They then fail with a completion code rather
// than appear to succeed.
//
// The iDRAC accepts them only in a session at the Administrator privilege
// level.
package dell
