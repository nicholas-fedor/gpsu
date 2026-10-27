// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

// Learning is the Learning settings page.
type Learning struct {
	// Notice confirms a change, or is "".
	Notice string

	// Error explains a change that failed, or is "".
	Error string

	// CSRFToken is the session's token. The form sends it.
	CSRFToken string

	// Tabs are the Settings pages' tabs.
	Tabs []Tab

	// Form is the learning settings as the form shows them.
	Form LearningForm
}

// LearningForm is the learning settings as typed. A refused form shows what
// was sent.
type LearningForm struct {
	// Target is the target temperature in °C.
	Target string

	// Margin is the margin in °C.
	Margin string

	// Step is the step in percentage points.
	Step string

	// MinWindows is the fewest steady windows a point needs.
	MinWindows string

	// At is the time of day learning runs, such as "04:00".
	At string

	// Zone names the time zone the time of day is in, such as "UTC".
	Zone string

	// Window is how many days back learning reads.
	Window Field
}
