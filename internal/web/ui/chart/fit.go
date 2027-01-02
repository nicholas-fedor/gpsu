// Copyright (c) Nicholas Fedor 2027 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package chart

import (
	"math"
	"unicode/utf8"
)

// fit is a width at which what a chart draws changes. The browser compares the
// classes with the real width, which the server can't know.
type fit struct {
	// shownFrom shows a text only in a plotting area of at least this width.
	shownFrom string

	// panelFrom stops the sliding of the hover panels in it from this width of
	// the plotting area up. They then stand beside their cursors.
	panelFrom string

	// panelBelow keeps the hover panels in it from standing beside their cursors
	// below this width of the plotting area. They then slide.
	panelBelow string

	// besideFrom shows a column only in a chart of at least this width.
	besideFrom string

	// belowUnder hides an element in a chart of at least this width.
	belowUnder string

	// width is the width in pixels.
	width float64
}

// charWidth is the width of one character in pixels. The chart's text is 11
// pixels of a monospaced font.
const charWidth = 6.6

// edgeRoom is the room right of a plotting area without a column of names, in
// pixels.
const edgeRoom = 20

// fits are the widths a chart adapts at, from narrow to wide. The classes are
// spelled out in full so Tailwind finds them.
var fits = []fit{
	{
		"hidden @min-[128px]/plot:inline",
		"@min-[128px]/plot:[&_.slides]:[transform:translateX(0)]",
		"@max-[128px]/plot:[&_.beside]:[transform:translateX(0)]",
		"hidden @min-[128px]/chart:block", "@min-[128px]/chart:hidden", 128,
	},
	{
		"hidden @min-[192px]/plot:inline",
		"@min-[192px]/plot:[&_.slides]:[transform:translateX(0)]",
		"@max-[192px]/plot:[&_.beside]:[transform:translateX(0)]",
		"hidden @min-[192px]/chart:block", "@min-[192px]/chart:hidden", 192,
	},
	{
		"hidden @min-[256px]/plot:inline",
		"@min-[256px]/plot:[&_.slides]:[transform:translateX(0)]",
		"@max-[256px]/plot:[&_.beside]:[transform:translateX(0)]",
		"hidden @min-[256px]/chart:block", "@min-[256px]/chart:hidden", 256,
	},
	{
		"hidden @min-[320px]/plot:inline",
		"@min-[320px]/plot:[&_.slides]:[transform:translateX(0)]",
		"@max-[320px]/plot:[&_.beside]:[transform:translateX(0)]",
		"hidden @min-[320px]/chart:block", "@min-[320px]/chart:hidden", 320,
	},
	{
		"hidden @min-[384px]/plot:inline",
		"@min-[384px]/plot:[&_.slides]:[transform:translateX(0)]",
		"@max-[384px]/plot:[&_.beside]:[transform:translateX(0)]",
		"hidden @min-[384px]/chart:block", "@min-[384px]/chart:hidden", 384,
	},
	{
		"hidden @min-[448px]/plot:inline",
		"@min-[448px]/plot:[&_.slides]:[transform:translateX(0)]",
		"@max-[448px]/plot:[&_.beside]:[transform:translateX(0)]",
		"hidden @min-[448px]/chart:block", "@min-[448px]/chart:hidden", 448,
	},
	{
		"hidden @min-[512px]/plot:inline",
		"@min-[512px]/plot:[&_.slides]:[transform:translateX(0)]",
		"@max-[512px]/plot:[&_.beside]:[transform:translateX(0)]",
		"hidden @min-[512px]/chart:block", "@min-[512px]/chart:hidden", 512,
	},
	{
		"hidden @min-[640px]/plot:inline",
		"@min-[640px]/plot:[&_.slides]:[transform:translateX(0)]",
		"@max-[640px]/plot:[&_.beside]:[transform:translateX(0)]",
		"hidden @min-[640px]/chart:block", "@min-[640px]/chart:hidden", 640,
	},
	{
		"hidden @min-[768px]/plot:inline",
		"@min-[768px]/plot:[&_.slides]:[transform:translateX(0)]",
		"@max-[768px]/plot:[&_.beside]:[transform:translateX(0)]",
		"hidden @min-[768px]/chart:block", "@min-[768px]/chart:hidden", 768,
	},
	{
		"hidden @min-[1024px]/plot:inline",
		"@min-[1024px]/plot:[&_.slides]:[transform:translateX(0)]",
		"@max-[1024px]/plot:[&_.beside]:[transform:translateX(0)]",
		"hidden @min-[1024px]/chart:block", "@min-[1024px]/chart:hidden", 1024,
	},
}

// neverFits is for something too wide for every width a chart adapts at. A text
// or a column stays hidden. A hover panel always slides.
var neverFits = fit{
	"hidden", "", "[&_.beside]:[transform:translateX(0)]", "hidden", "", math.Inf(1),
}

// fitOf returns the narrowest width a chart adapts at that holds something.
//
// Parameters:
//   - needed: the room it needs in pixels.
//
// Returns:
//   - *fit: the width, or one no chart reaches when none is wide enough.
func fitOf(needed float64) *fit {
	for i := range fits {
		if fits[i].width >= needed {
			return &fits[i]
		}
	}

	return &neverFits
}

// textWidth returns how wide a text draws.
//
// Parameters:
//   - text: the text.
//
// Returns:
//   - float64: its width in pixels.
func textWidth(text string) float64 {
	return charWidth * float64(utf8.RuneCountInString(text))
}
