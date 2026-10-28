// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package uitest

import (
	"regexp"
	"strconv"
)

// ShownTab returns a pattern that matches the filter tab a list shows, with
// its count.
//
// Parameters:
//   - label: the tab's label such as "Admins".
//   - count: how many items the tab counts.
//
// Returns:
//   - *[regexp.Regexp]: the pattern.
func ShownTab(label string, count int) *regexp.Regexp {
	return regexp.MustCompile(`aria-current="page">\s*` + regexp.QuoteMeta(label) + `\s*<span[^>]*>` +
		strconv.Itoa(count) + `</span>`)
}

// Tab returns a pattern that matches a list's filter tab with its count,
// shown or not.
//
// Parameters:
//   - label: the tab's label such as "Admins".
//   - count: how many items the tab counts.
//
// Returns:
//   - *[regexp.Regexp]: the pattern.
func Tab(label string, count int) *regexp.Regexp {
	return regexp.MustCompile(`>\s*` + regexp.QuoteMeta(label) + `\s*<span[^>]*>` + strconv.Itoa(count) + `</span>`)
}
