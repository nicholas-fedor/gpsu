// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"github.com/a-h/templ"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// Notifications is the Notifications settings page.
type Notifications struct {
	// Editor adds or changes a target, or is nil when the page cannot.
	Editor *Editor

	// Deleting asks to confirm deleting a target, or is nil.
	Deleting *TargetRow

	// Notice confirms a change, or is "".
	Notice string

	// Error explains a change that failed, or is "".
	Error string

	// CSRFToken is the session's token. Every form sends it.
	CSRFToken string

	// Older links to older notifications, or is "" on the last page.
	Older string

	// Tabs are the Settings pages' tabs.
	Tabs []Tab

	// Targets are the targets in name order.
	Targets []TargetRow

	// History lists the recent notifications from newest to oldest.
	History []HistoryRow

	// Events lists the events gpsu sends from most to least urgent.
	Events []EventRow

	// Rules says where targets may send.
	Rules Rules

	// Editable reports that targets can be added and changed here.
	Editable bool
}

// TargetRow is one target in the list.
type TargetRow struct {
	// ID identifies it.
	ID string

	// Name names it.
	Name string

	// Minimum names its minimum severity.
	Minimum string

	// SendsTo is its URL without credentials.
	SendsTo string

	// MinimumTone is how its minimum reads.
	MinimumTone ui.Tone

	// Disabled marks a target that receives nothing.
	Disabled bool

	// NeedsURL marks a target whose URL must be entered again.
	NeedsURL bool
}

// HistoryRow is one notification gpsu sent.
type HistoryRow struct {
	// ID identifies it.
	ID string

	// Time is when it happened.
	Time string

	// Severity names how urgent it was.
	Severity string

	// Title is its summary.
	Title string

	// Delivery says what became of it at each target.
	Delivery string

	// Reasons say why each failure failed, or is "".
	Reasons string

	// Tone is how its severity reads.
	Tone ui.Tone

	// Trouble marks a notification some target did not get.
	Trouble bool
}

// EventRow is one kind of event gpsu sends.
type EventRow struct {
	// Event describes it.
	Event string

	// Severity names how urgent it is.
	Severity string

	// Tone is how its severity reads.
	Tone ui.Tone
}

// Editor adds a target or changes one.
type Editor struct {
	// ID is the target changed, or "" for a new one.
	ID string

	// Name is its name.
	Name string

	// Minimum is its minimum severity's value: "info", "warning", or
	// "critical".
	Minimum string

	// HasURL reports that the target has a URL. An empty field keeps it.
	HasURL bool

	// Enabled lets it receive events.
	Enabled bool
}

// Shoutrrr's documentation, which the editor links beside the URL field.
const (
	// shoutrrrServices lists every service and its URL format.
	shoutrrrServices templ.SafeURL = "https://shoutrrr.nickfedor.com/latest/services/overview/"

	// shoutrrrPlayground builds and checks a URL in the browser.
	shoutrrrPlayground templ.SafeURL = "https://shoutrrr.nickfedor.com/latest/playground/"
)

// Severities are the minimum severities a target can have.
var Severities = []Option{
	{Value: "info", Label: "Info"}, {Value: "warning", Label: "Warning"}, {Value: "critical", Label: "Critical"},
}
