// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestOverrideDecides covers whether the fans follow an override. A safety
// reason overrules both kinds. A fixed speed waits while the iDRAC has the
// fans. A new handoff decides at once on a server still too warm after an
// earlier one.
func TestOverrideDecides(t *testing.T) {
	t.Parallel()

	fixed, auto := &Override{Kind: OverrideFixed}, &Override{Kind: OverrideAuto}

	for name, test := range map[string]struct {
		override *Override
		mode     Mode
		reason   Reason
		want     bool
	}{
		"none":                    {nil, ModeManual, "", false},
		"fixed":                   {fixed, ModeManual, "", true},
		"fixed at the maximum":    {fixed, ModeManual, ReasonControlTemp, false},
		"fixed after an auto one": {fixed, ModeAuto, ReasonOverride, false},
		"fixed while too warm":    {fixed, ModeAuto, ReasonTooWarm, false},
		"auto":                    {auto, ModeAuto, ReasonOverride, true},
		"auto while too warm":     {auto, ModeAuto, ReasonTooWarm, true},
		"auto since the reading":  {auto, ModeManual, "", true},
		"auto at the maximum":     {auto, ModeManual, ReasonInlet, false},
	} {
		assert.Equal(t, test.want, test.override.Decides(test.mode, test.reason), name)
	}
}
