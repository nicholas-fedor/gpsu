// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import "net/url"

// ListControls is the search box and the filter tabs above a list. The
// search goes in ?q= and the filter in ?filter=.
type ListControls struct {
	// Path is the list's path such as "/users".
	Path string

	// Query is the search, or "".
	Query string

	// Chosen is the key of the filter shown, or "" for every item.
	Chosen string

	// Search names the search box for screen readers such as "Search users".
	Search string

	// Placeholder says what the search box matches.
	Placeholder string

	// Narrow names the filter tabs for screen readers such as "Filter users".
	Narrow string

	// Filters are the tabs in order.
	Filters []Filter
}

// Filter is one tab that narrows a list.
type Filter struct {
	// Key is what the tab sends as ?filter=, or "" for every item.
	Key string

	// Label names it such as "Admins".
	Label string

	// Count is how many items it shows.
	Count int
}

// Href returns the list's path with its search and a filter.
//
// Parameters:
//   - key: the filter, or "" for every item.
//
// Returns:
//   - string: the path such as "/users?filter=admin&q=kim".
func (c *ListControls) Href(key string) string {
	values := url.Values{}
	if c.Query != "" {
		values.Set("q", c.Query)
	}

	if key != "" {
		values.Set("filter", key)
	}

	if len(values) == 0 {
		return c.Path
	}

	return c.Path + "?" + values.Encode()
}
