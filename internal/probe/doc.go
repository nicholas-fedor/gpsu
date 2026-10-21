// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package probe logs in to a BMC and describes it without changing anything:
// its Device ID, every analog sensor and its reading, and its DCMI power
// reading. [Render] formats the result for a terminal, listing each sensor by
// the number, name, and entity the configuration selects sensors with.
package probe
