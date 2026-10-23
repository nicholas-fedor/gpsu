// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package access

import (
	"slices"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/auth"
)

// Capability names something a role may be allowed to do.
type Capability string

// Range is the longest time range a role may chart.
type Range string

// TokenAccess is what a role's personal API tokens may do.
type TokenAccess string

// Policy is what one role may do.
type Policy struct {
	// Grants are the capabilities the role has.
	Grants map[Capability]bool `json:"grants"`

	// Role is the role.
	Role auth.Role `json:"role"`

	// LongestRange is the longest time range the role may chart.
	LongestRange Range `json:"longestRange"`

	// TokenAccess is what the role's personal API tokens may do.
	TokenAccess TokenAccess `json:"tokenAccess"`
}

// Limits bound what each non-admin may build.
type Limits struct {
	// DashboardsPerUser is the most dashboards one user may own.
	DashboardsPerUser int `json:"dashboardsPerUser"`

	// WidgetsPerDashboard is the most widgets on one dashboard.
	WidgetsPerDashboard int `json:"widgetsPerDashboard"`

	// SeriesPerChart is the most series one chart may draw.
	SeriesPerChart int `json:"seriesPerChart"`
}

// Capabilities.
const (
	// SeeSharedDashboards lets a role see the dashboards others share.
	SeeSharedDashboards Capability = "seeSharedDashboards"

	// BuildDashboards lets a role build its own dashboards.
	BuildDashboards Capability = "buildDashboards"

	// ShareDashboards lets a role share a dashboard with everyone.
	ShareDashboards Capability = "shareDashboards"

	// ChartReadings lets a role chart temperatures, fans, and power.
	ChartReadings Capability = "chartReadings"

	// ChartControl lets a role see who controls the fans and every hand-off.
	ChartControl Capability = "chartControl"

	// SeeOverrideActors lets a role see who set an override.
	SeeOverrideActors Capability = "seeOverrideActors"

	// SeeConnection lets a role chart connection health and see BMC
	// firmware.
	SeeConnection Capability = "seeConnection"

	// HandToIDRAC lets a role hand a server's fans to the iDRAC.
	HandToIDRAC Capability = "handToIdrac"

	// CreateTokens lets a role create personal API tokens.
	CreateTokens Capability = "createTokens"
)

// Ranges in order from the shortest.
const (
	// RangeHour is one hour.
	RangeHour Range = "1h"

	// RangeSixHours is six hours.
	RangeSixHours Range = "6h"

	// RangeDay is 24 hours.
	RangeDay Range = "24h"

	// RangeWeek is seven days.
	RangeWeek Range = "7d"

	// RangeMonth is 30 days.
	RangeMonth Range = "30d"

	// RangeYear is 365 days.
	RangeYear Range = "1y"

	// RangeAll is everything the database keeps.
	RangeAll Range = "all"
)

// Token access.
const (
	// TokenRead lets a token only read.
	TokenRead TokenAccess = "read"

	// TokenRole lets a token do what its owner's role may.
	TokenRole TokenAccess = "role"
)

// day is 24 hours.
const day = 24 * time.Hour

// capabilities lists every capability.
var capabilities = []Capability{
	SeeSharedDashboards, BuildDashboards, ShareDashboards, ChartReadings, ChartControl, SeeOverrideActors,
	SeeConnection, HandToIDRAC, CreateTokens,
}

// capabilityLabels say what each capability lets a role do.
var capabilityLabels = map[Capability]string{
	SeeSharedDashboards: "See shared dashboards",
	BuildDashboards:     "Build your own dashboards",
	ShareDashboards:     "Share dashboards with everyone",
	ChartReadings:       "Chart temperatures, fans, and power",
	ChartControl:        "See who controls the fans and every hand-off",
	SeeOverrideActors:   "See who set an override",
	SeeConnection:       "See connection health",
	HandToIDRAC:         "Hand a server to the iDRAC",
	CreateTokens:        "Create API tokens",
}

// ranges lists every range in order from the shortest.
var ranges = []Range{RangeHour, RangeSixHours, RangeDay, RangeWeek, RangeMonth, RangeYear, RangeAll}

// rangeLabels name each range.
var rangeLabels = map[Range]string{
	RangeHour:     "1 hour",
	RangeSixHours: "6 hours",
	RangeDay:      "24 hours",
	RangeWeek:     "7 days",
	RangeMonth:    "30 days",
	RangeYear:     "1 year",
	RangeAll:      "Everything kept",
}

// rangeDurations maps each range to its length. [RangeAll] has no length and
// so has no entry.
//
//exhaustive:ignore
var rangeDurations = map[Range]time.Duration{
	RangeHour:     time.Hour,
	RangeSixHours: 6 * time.Hour, //nolint:mnd // The range's own length.
	RangeDay:      day,
	RangeWeek:     7 * day,   //nolint:mnd // The range's own length.
	RangeMonth:    30 * day,  //nolint:mnd // The range's own length.
	RangeYear:     365 * day, //nolint:mnd // The range's own length.
}

// Capabilities returns every capability.
//
// Returns:
//   - []Capability: the capabilities in the order the Access page lists them.
func Capabilities() []Capability {
	return slices.Clone(capabilities)
}

// Ranges returns every range.
//
// Returns:
//   - []Range: the ranges in order from the shortest.
func Ranges() []Range {
	return slices.Clone(ranges)
}

// Configurable reports whether an admin may change a capability for a role.
// Admins always have everything. An operator's hand-off comes with the role.
//
// Parameters:
//   - role: the role.
//   - capability: the capability.
//
// Returns:
//   - bool: true when it may change.
func Configurable(role auth.Role, capability Capability) bool {
	switch role {
	case auth.RoleViewer:
		return true
	case auth.RoleOperator:
		return capability != HandToIDRAC
	default:
		return false
	}
}

// DefaultLimits returns the limits that apply until an admin changes them.
//
// Returns:
//   - Limits: the limits.
func DefaultLimits() Limits {
	return Limits{DashboardsPerUser: 5, WidgetsPerDashboard: 12, SeriesPerChart: 8} //nolint:mnd // The defaults.
}

// DefaultPolicy returns a role's policy before any admin change. Viewers and
// operators start locked down. Admins have everything.
//
// Parameters:
//   - role: the role.
//
// Returns:
//   - Policy: the policy. An unknown role has no capabilities and the
//     shortest range.
func DefaultPolicy(role auth.Role) Policy {
	policy := Policy{Grants: make(map[Capability]bool), Role: role, LongestRange: RangeHour, TokenAccess: TokenRead}

	switch role {
	case auth.RoleViewer:
		policy.LongestRange = RangeDay
		policy.grant(SeeSharedDashboards, ChartReadings, ChartControl)
	case auth.RoleOperator:
		policy.LongestRange = RangeMonth
		policy.grant(SeeSharedDashboards, BuildDashboards, ChartReadings, ChartControl, SeeOverrideActors,
			HandToIDRAC)
	case auth.RoleAdmin:
		policy.LongestRange, policy.TokenAccess = RangeAll, TokenRole
		policy.grant(capabilities...)
	default:
	}

	return policy
}

// Label says what a capability lets a role do in the words the web pages use.
//
// Returns:
//   - string: the label, or the capability's name for one this package
//     does not define.
func (c Capability) Label() string {
	if label, ok := capabilityLabels[c]; ok {
		return label
	}

	return string(c)
}

// Allows reports whether the role may chart the whole of a range.
//
// Parameters:
//   - span: the range.
//
// Returns:
//   - bool: true when the role's longest range covers it.
func (p Policy) Allows(span Range) bool {
	if span == RangeAll {
		return p.LongestRange == RangeAll
	}

	length, ok := span.Duration()

	return ok && p.Clamp(length) == length
}

// Can reports whether the role has a capability.
//
// Parameters:
//   - capability: the capability.
//
// Returns:
//   - bool: true when granted.
func (p Policy) Can(capability Capability) bool {
	return p.Grants[capability]
}

// Clamp shortens a time range to the longest the role may chart.
//
// Parameters:
//   - length: the range asked for.
//
// Returns:
//   - [time.Duration]: the range allowed.
func (p Policy) Clamp(length time.Duration) time.Duration {
	longest, limited := p.LongestRange.Duration()
	if limited {
		return min(length, longest)
	}

	return length
}

// grant gives the role capabilities. Grants is a map. The receiver's copy
// therefore shares it.
//
// Parameters:
//   - granted: the capabilities.
func (p Policy) grant(granted ...Capability) {
	for _, capability := range granted {
		p.Grants[capability] = true
	}
}

// Duration returns a range's length.
//
// Returns:
//   - [time.Duration]: the length, or 0 for [RangeAll].
//   - bool: false for [RangeAll]. That range has no limit.
func (r Range) Duration() (time.Duration, bool) {
	length, ok := rangeDurations[r]

	return length, ok
}

// Label names a range such as "24 hours".
//
// Returns:
//   - string: the name, or the range itself for one this package does not
//     define.
func (r Range) Label() string {
	if label, ok := rangeLabels[r]; ok {
		return label
	}

	return string(r)
}

// Valid reports a known range.
//
// Returns:
//   - bool: true for a range this package defines.
func (r Range) Valid() bool {
	_, limited := rangeDurations[r]

	return limited || r == RangeAll
}

// Valid reports known token access.
//
// Returns:
//   - bool: true for [TokenRead] or [TokenRole].
func (t TokenAccess) Valid() bool {
	return t == TokenRead || t == TokenRole
}
