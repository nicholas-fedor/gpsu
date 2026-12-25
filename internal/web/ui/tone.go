// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

// Tone is how a state reads at a glance. A normal state is neutral. Any other is
// colored, whether or not it needs attention.
type Tone string

// Tones.
const (
	// ToneNormal is gpsu controlling the fans as configured.
	ToneNormal Tone = "normal"

	// ToneInfo is a person's override.
	ToneInfo Tone = "info"

	// ToneWarn is passive mode or the iDRAC controlling the fans for safety.
	ToneWarn Tone = "warn"

	// ToneCritical is a server whose sensors cannot be read.
	ToneCritical Tone = "critical"
)

// badgeShape is the shape every badge shares: a 1 px outline around an
// uppercase label, with no fill.
const badgeShape = "inline-block border px-1.5 text-xs whitespace-nowrap uppercase leading-5 tracking-wide "

// badges are the colors of each tone's badge. They are spelled out in full
// so Tailwind finds them.
var badges = map[Tone]string{
	ToneNormal:   "border-text text-text",
	ToneInfo:     "border-info text-info-text",
	ToneWarn:     "border-warn text-warn-text",
	ToneCritical: "border-critical text-critical-text",
}

// BadgeClass returns the classes of a tone's badge: its shape and its colors.
//
// Parameters:
//   - tone: the tone.
//
// Returns:
//   - string: the classes, the normal tone's for an unknown one.
func BadgeClass(tone Tone) string {
	if colors, ok := badges[tone]; ok {
		return badgeShape + colors
	}

	return badgeShape + badges[ToneNormal]
}
