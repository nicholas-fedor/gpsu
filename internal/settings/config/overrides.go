// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"fmt"
	"time"
)

// OverrideSettings configure the overrides users set. Fields left out take
// their defaults.
type OverrideSettings struct {
	// Longest is the longest an override may last. Admins may lower it on the
	// Settings page. They may never raise it.
	Longest *time.Duration `json:"longest,omitempty" yaml:"longest,omitempty"`
}

// Override defaults and bounds.
const (
	// DefaultLongestOverride is the longest an override may last.
	DefaultLongestOverride = 24 * time.Hour

	// minLongestOverride is the least the longest override may be.
	minLongestOverride = time.Hour

	// maxLongestOverride is the most the longest override may be. That way a
	// forgotten override still ends within a week.
	maxLongestOverride = 7 * 24 * time.Hour
)

// errLongestOverride reports a longest override out of bounds.
var errLongestOverride = fmt.Errorf("overrides.longest must be from %s to %s", minLongestOverride,
	maxLongestOverride)

// Resolve applies the defaults and checks the override settings.
//
// Returns:
//   - [time.Duration]: the longest an override may last.
//   - error: [ErrInvalidSetting] for a longest override out of bounds.
func (o OverrideSettings) Resolve() (time.Duration, error) {
	if o.Longest == nil {
		return DefaultLongestOverride, nil
	}

	if *o.Longest < minLongestOverride || *o.Longest > maxLongestOverride {
		return 0, fmt.Errorf("%w: %w", ErrInvalidSetting, errLongestOverride)
	}

	return *o.Longest, nil
}
