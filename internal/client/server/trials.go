// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"time"

	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// AnticipationEdits are anticipation's settings a command changes. A nil
// field stays as it is.
type AnticipationEdits struct {
	// Trial is how it runs, or nil. "" turns it off.
	Trial *string

	// Ramp is the points added for each 10 W expected, or nil.
	Ramp *Value[float64]

	// Lead is how long before the load the ramp begins, or nil.
	Lead *Value[time.Duration]
}

// InletHoldEdits are the inlet hold's settings a command changes. A nil
// field stays as it is.
type InletHoldEdits struct {
	// Trial is how it runs, or nil. "" turns it off.
	Trial *string

	// Hold is how long a new inlet reading must last, or nil.
	Hold *Value[time.Duration]
}

// apply applies the edits to a server's anticipation.
//
// Parameters:
//   - settings: the settings to change.
func (a *AnticipationEdits) apply(settings *config.AnticipationSettings) {
	if a.Trial != nil {
		settings.Trial = *a.Trial
	}

	applyValue(a.Ramp, &settings.Ramp)
	applyValue(a.Lead, &settings.Lead)
}

// apply applies the edits to a server's inlet hold.
//
// Parameters:
//   - settings: the settings to change.
func (h *InletHoldEdits) apply(settings *config.InletHoldSettings) {
	if h.Trial != nil {
		settings.Trial = *h.Trial
	}

	applyValue(h.Hold, &settings.Hold)
}
