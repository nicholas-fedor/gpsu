// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// AnticipationSettings set how a server ramps its fans ahead of load that
// recurs at the same time each day. Fields left out take their defaults.
type AnticipationSettings struct {
	// Ramp overrides [DefaultAnticipationRamp].
	Ramp *float64 `json:"ramp,omitempty"`

	// Lead overrides [DefaultAnticipationLead].
	Lead *time.Duration `json:"lead,omitempty"`

	// Trial is "off", "record", "alternate", or "on". It is empty for off.
	Trial string `json:"trial,omitempty"`
}

// InletHoldSettings set how long a new inlet reading must last before the
// inlet offsets read it. Fields left out take their defaults.
type InletHoldSettings struct {
	// Hold overrides [DefaultInletHold].
	Hold *time.Duration `json:"hold,omitempty"`

	// Trial is "off", "record", or "on". It is empty for off.
	Trial string `json:"trial,omitempty"`
}

// Trial defaults.
const (
	// DefaultAnticipationRamp adds 4 points of fan speed for each 10 W of
	// expected load. A replay of the R730xd's recorded week chose it.
	DefaultAnticipationRamp = 4

	// DefaultAnticipationLead starts a ramp a minute before expected load.
	// A heatsink cools in about that time.
	DefaultAnticipationLead = time.Minute

	// DefaultInletHold makes a new inlet reading last 30 minutes before the
	// inlet offsets read it.
	DefaultInletHold = 30 * time.Minute
)

// resolve applies the defaults.
//
// Returns:
//   - control.Anticipation: the controller's anticipation.
func (a AnticipationSettings) resolve() control.Anticipation {
	resolved := control.Anticipation{
		Trial: control.Trial(a.Trial), Ramp: DefaultAnticipationRamp, Lead: DefaultAnticipationLead,
	}

	if a.Ramp != nil {
		resolved.Ramp = *a.Ramp
	}

	if a.Lead != nil {
		resolved.Lead = *a.Lead
	}

	return resolved
}

// resolve applies the defaults.
//
// Returns:
//   - control.InletHold: the controller's inlet hold.
func (h InletHoldSettings) resolve() control.InletHold {
	resolved := control.InletHold{Trial: control.Trial(h.Trial), Hold: DefaultInletHold}

	if h.Hold != nil {
		resolved.Hold = *h.Hold
	}

	return resolved
}
