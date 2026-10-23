// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

// Fleet is who controls each server's fans. It also holds the control that
// hands them all to the iDRAC.
type Fleet struct {
	// HandAll says how long handing all to the iDRAC lasts. An example is
	// "1 hour". It is "" when the user may not hand off.
	HandAll string

	// Servers are who controls each server's fans.
	Servers []ui.ControlView
}
