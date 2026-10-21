// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package handoff gives fan control back to a BMC's own thermal algorithm.
//
// It is the emergency stop: whatever the controller was doing, after a
// handoff the iDRAC runs the fans again. It opens its own short session, so it
// works while the controller is stopped or broken.
package handoff
