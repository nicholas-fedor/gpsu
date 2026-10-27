// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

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

	// KeyLine says whether targets can be added here and under which key.
	KeyLine string

	// Counts says how many targets come from where.
	Counts string

	// Older links to older notifications, or is "" on the last page.
	Older string

	// Tabs are the Settings pages' tabs.
	Tabs []Tab

	// Targets are the targets. Those from the configuration file come
	// first.
	Targets []TargetRow

	// History lists the recent notifications from newest to oldest.
	History []HistoryRow

	// Events lists the events gpsu sends from most to least urgent.
	Events []EventRow

	// Off reports a configuration without a notifications block.
	Off bool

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

	// FromConfig marks a target from the configuration file.
	FromConfig bool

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

// ConfigSnippet is an example of the configuration file's seal and
// notifications blocks.
const ConfigSnippet = `seal:
  keyFile: /run/secrets/gpsu-seal-key
notifications:
  targets:
    - name: phone
      urlFile: /run/secrets/notify-url
      minSeverity: warning`

// Severities are the minimum severities a target can have.
var Severities = []Option{
	{Value: "info", Label: "Info"}, {Value: "warning", Label: "Warning"}, {Value: "critical", Label: "Critical"},
}
