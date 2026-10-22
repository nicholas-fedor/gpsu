// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import "github.com/nicholas-fedor/gpsu/internal/web/ui/chart"

// ValueView is a value widget's latest value.
type ValueView struct {
	// Spark is its recent history, drawn small, or nil.
	Spark *chart.Chart

	// Text is the value.
	Text string

	// Unit is its unit.
	Unit string

	// Note says more about it, such as its time.
	Note string
}

// ControlView is who controls a server's fans.
type ControlView struct {
	// Server is the server's name.
	Server string

	// Label says who, such as "Curve · 11%".
	Label string

	// Detail says more, such as when an override ends.
	Detail string

	// Tone is how it reads at a glance.
	Tone Tone
}

// EventView is one event of a server.
type EventView struct {
	// Time is when it happened.
	Time string

	// Label names it, such as "Override".
	Label string

	// Detail says more about it.
	Detail string

	// Tone is how it reads at a glance.
	Tone Tone
}

// badges are the classes of each tone's badge, spelled out in full so
// Tailwind finds them.
var badges = map[Tone]string{
	ToneNormal:   "bg-surface-muted text-text",
	ToneInfo:     "bg-info-soft text-info-text",
	ToneWarn:     "bg-warn-soft text-warn-text",
	ToneCritical: "bg-critical-soft text-critical-text",
}

// badgeClass returns the classes of a tone's badge.
//
// Parameters:
//   - tone: the tone.
//
// Returns:
//   - string: the classes, the normal tone's for an unknown one.
func badgeClass(tone Tone) string {
	if class, ok := badges[tone]; ok {
		return class
	}

	return badges[ToneNormal]
}
