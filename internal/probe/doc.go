// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package probe logs in to a BMC and describes it without changing anything.
//
// It reads the Device ID and every analog sensor with its reading. It also
// reads the DCMI power reading. [Render] formats the result for a terminal. It
// lists each sensor by the number, name, and entity that the configuration
// selects sensors with.
package probe
