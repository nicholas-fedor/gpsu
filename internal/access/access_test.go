// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package access

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/auth"
)

// TestDefaultPolicy covers the secure defaults. Viewers and operators start
// locked down. Admins have everything. An unknown role has nothing.
func TestDefaultPolicy(t *testing.T) {
	t.Parallel()

	viewer := DefaultPolicy(auth.RoleViewer)
	assert.Equal(t, map[Capability]bool{SeeSharedDashboards: true, ChartReadings: true, ChartControl: true},
		viewer.Grants)
	assert.Equal(t, RangeDay, viewer.LongestRange)
	assert.Equal(t, TokenRead, viewer.TokenAccess)

	operator := DefaultPolicy(auth.RoleOperator)
	assert.True(t, operator.Can(BuildDashboards))
	assert.True(t, operator.Can(HandToIDRAC))
	assert.False(t, operator.Can(ShareDashboards))
	assert.False(t, operator.Can(SeeConnection))
	assert.False(t, operator.Can(CreateTokens))
	assert.Equal(t, RangeMonth, operator.LongestRange)

	admin := DefaultPolicy(auth.RoleAdmin)
	for _, capability := range Capabilities() {
		assert.True(t, admin.Can(capability), "%+v", capability)
	}

	assert.Equal(t, RangeAll, admin.LongestRange)
	assert.Equal(t, TokenRole, admin.TokenAccess)

	assert.Empty(t, DefaultPolicy("").Grants)
}

// TestClamp covers ranges: a limited role's range is shortened, and an
// unlimited one is kept.
func TestClamp(t *testing.T) {
	t.Parallel()

	week := 7 * day

	viewer := DefaultPolicy(auth.RoleViewer)
	assert.Equal(t, day, viewer.Clamp(week))
	assert.Equal(t, time.Hour, viewer.Clamp(time.Hour))

	admin := DefaultPolicy(auth.RoleAdmin)
	assert.Equal(t, 1000*day, admin.Clamp(1000*day))
}

// TestRange covers each range's length and validity.
func TestRange(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		r       Range
		length  time.Duration
		limited bool
	}{
		{RangeHour, time.Hour, true},
		{RangeSixHours, 6 * time.Hour, true},
		{RangeDay, day, true},
		{RangeWeek, 7 * day, true},
		{RangeMonth, 30 * day, true},
		{RangeYear, 365 * day, true},
		{RangeAll, 0, false},
	} {
		length, limited := test.r.Duration()
		assert.Equal(t, test.length, length, "%+v", test.r)
		assert.Equal(t, test.limited, limited, "%+v", test.r)
		assert.True(t, test.r.Valid(), "%+v", test.r)
	}

	assert.False(t, Range("2w").Valid())
	assert.False(t, TokenAccess("write").Valid())
}

// TestResolve covers an admin's changes. Configurable ones apply. Changes to
// what comes with a role are ignored, and so are changes for admins.
func TestResolve(t *testing.T) {
	t.Parallel()

	viewer := resolve(auth.RoleViewer, Override{
		Grants:       map[Capability]bool{CreateTokens: true, ChartControl: false, HandToIDRAC: true},
		LongestRange: RangeWeek, TokenAccess: TokenRole,
	})
	assert.True(t, viewer.Can(CreateTokens))
	assert.True(t, viewer.Can(HandToIDRAC))
	assert.False(t, viewer.Can(ChartControl))
	assert.NotContains(t, viewer.Grants, ChartControl, "a revoked capability is not listed")
	assert.Equal(t, RangeWeek, viewer.LongestRange)
	assert.Equal(t, TokenRead, viewer.TokenAccess, "a viewer's tokens only read")

	operator := resolve(auth.RoleOperator, Override{
		Grants: map[Capability]bool{HandToIDRAC: false}, LongestRange: "", TokenAccess: TokenRole,
	})
	assert.True(t, operator.Can(HandToIDRAC), "the hand-off comes with the role")
	assert.Equal(t, TokenRole, operator.TokenAccess)

	admin := resolve(auth.RoleAdmin, Override{
		Grants: map[Capability]bool{SeeConnection: false}, LongestRange: RangeHour, TokenAccess: TokenRead,
	})
	assert.Equal(t, DefaultPolicy(auth.RoleAdmin), admin)
}
