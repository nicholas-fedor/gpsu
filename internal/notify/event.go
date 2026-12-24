// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Severity is how urgent an event is.
type Severity int

// Event is one thing worth telling people.
type Event struct {
	// Time is when it happened.
	Time time.Time

	// Server is the server it concerns, or "" for gpsu itself.
	Server string

	// Title is a short summary.
	Title string

	// Message says what happened. It names the server and makes sense without
	// the title, because some services show no title.
	Message string

	// Link is a page about it, or "" for none.
	Link string

	// id identifies it in the history, or is "" without one.
	id string

	// Severity is how urgent it is.
	Severity Severity
}

// Severities are listed from least urgent to most urgent.
const (
	// SeverityInfo is news such as a recovery.
	SeverityInfo Severity = iota + 1

	// SeverityWarning needs a look soon.
	SeverityWarning

	// SeverityCritical needs a look now.
	SeverityCritical
)

// severityNames names each severity.
var severityNames = map[Severity]string{
	SeverityInfo:     "info",
	SeverityWarning:  "warning",
	SeverityCritical: "critical",
}

// ErrSeverity reports a severity name that is not known.
var ErrSeverity = errors.New("notify: severity is not one of info, warning, or critical")

// ParseSeverity reads a severity's name.
//
// Parameters:
//   - name: "info", "warning", or "critical" in any case.
//
// Returns:
//   - Severity: the severity.
//   - error: [ErrSeverity] for any other name.
func ParseSeverity(name string) (Severity, error) {
	for severity, known := range severityNames {
		if strings.EqualFold(name, known) {
			return severity, nil
		}
	}

	return 0, fmt.Errorf("%w: %q", ErrSeverity, name)
}

// String names the severity.
//
// Returns:
//   - string: the name, or "unknown".
func (s Severity) String() string {
	if name, ok := severityNames[s]; ok {
		return name
	}

	return "unknown"
}
