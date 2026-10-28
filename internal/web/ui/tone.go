// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

// Tone is how a state reads at a glance. A normal state is neutral. Only a
// state that needs attention is colored.
type Tone string

// Tones.
const (
	// ToneNormal is gpsu controlling the fans as configured.
	ToneNormal Tone = "normal"

	// ToneInfo is a person's override.
	ToneInfo Tone = "info"

	// ToneWarn is the iDRAC controlling the fans or passive mode.
	ToneWarn Tone = "warn"

	// ToneCritical is a server whose sensors cannot be read.
	ToneCritical Tone = "critical"
)

// badges are the classes of each tone's badge. They are spelled out in full
// so Tailwind finds them.
var badges = map[Tone]string{
	ToneNormal:   "bg-surface-muted text-text",
	ToneInfo:     "bg-info-soft text-info-text",
	ToneWarn:     "bg-warn-soft text-warn-text",
	ToneCritical: "bg-critical-soft text-critical-text",
}

// BadgeClass returns the classes of a tone's badge.
//
// Parameters:
//   - tone: the tone.
//
// Returns:
//   - string: the classes, the normal tone's for an unknown one.
func BadgeClass(tone Tone) string {
	if class, ok := badges[tone]; ok {
		return class
	}

	return badges[ToneNormal]
}
