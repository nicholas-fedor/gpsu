// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"errors"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Override replaces the policy's fan speed or hands control to the iDRAC
// until it expires. It never bypasses the governor. A fixed speed is still
// kept within the hard limits and slew limit. A handoff the policy decides
// still happens.
type Override struct {
	// Expires is when the override ends.
	Expires time.Time `json:"expires"`

	// Actor is who set it.
	Actor string `json:"actor"`

	// Kind is what the override does.
	Kind OverrideKind `json:"kind"`

	// Percent is the fixed speed for [OverrideFixed].
	Percent float64 `json:"percent,omitempty"`
}

// OverrideKind is what an override does.
type OverrideKind string

// Override kinds.
const (
	// OverrideFixed sets a fixed fan speed.
	OverrideFixed OverrideKind = "fixed"

	// OverrideAuto hands fan control to the iDRAC. It shares the name of the
	// mode it sets.
	OverrideAuto = OverrideKind(ModeAuto)
)

// ReasonOverride means an override decided the speed or the handoff. A command
// carries it only for a handoff.
const ReasonOverride Reason = "override"

// ErrOverride reports an override that cannot be applied.
var ErrOverride = errors.New("control: invalid override")

// Decides reports whether the fans follow the override. A failed read, a
// missing temperature, or a temperature at its limit overrules it. A fixed
// speed also waits while the iDRAC keeps the fans after a handoff. A server
// still too warm after an earlier override to iDRAC auto doesn't overrule a
// new one.
//
// Parameters:
//   - mode: who controls the fans.
//   - reason: why the last command was sent.
//
// Returns:
//   - bool: false for a nil override.
func (o *Override) Decides(mode Mode, reason Reason) bool {
	switch {
	case o == nil:
		return false
	case o.Kind == OverrideAuto:
		return !reason.Protects() || reason == ReasonTooWarm
	default:
		return !reason.Protects() && mode != ModeAuto
	}
}

// Validate checks an override.
//
// Returns:
//   - error: [ErrOverride] describing the first problem.
func (o *Override) Validate() error {
	switch {
	case o.Kind != OverrideFixed && o.Kind != OverrideAuto:
		return refusal.Newf(ErrOverride, "kind %q, want fixed or auto", o.Kind)
	case o.Kind == OverrideFixed && !util.Within(o.Percent, 0, maxPercent):
		return refusal.Newf(ErrOverride, "percent %g is outside 0 to 100", o.Percent)
	case o.Expires.IsZero():
		return refusal.Newf(ErrOverride, "no expiry")
	default:
		return nil
	}
}

// apply replaces a decision's speed or hands control off. A decision that
// already hands off is kept. An override therefore never holds fans down past
// a handoff limit.
//
// Parameters:
//   - decision: the policy's decision.
//
// Returns:
//   - Decision: the decision with the override applied.
func (o *Override) apply(decision Decision) Decision {
	if decision.Handoff {
		return decision
	}

	decision.Reason = ReasonOverride

	if o.Kind == OverrideAuto {
		decision.Handoff = true

		return decision
	}

	decision.Percent = o.Percent

	return decision
}
