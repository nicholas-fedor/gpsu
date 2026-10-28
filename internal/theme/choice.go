// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import "github.com/nicholas-fedor/gpsu/internal/refusal"

// Mode is whether pages are light, dark, or follow the device.
type Mode string

// Choice is the themes someone picked. An empty field means the site's
// default.
type Choice struct {
	// Mode is light, dark, or system.
	Mode Mode `json:"mode"`

	// Light is the theme for light pages.
	Light string `json:"light"`

	// Dark is the theme for dark pages.
	Dark string `json:"dark"`
}

// Selection is the themes a page draws with.
type Selection struct {
	// Light is the theme for light pages.
	Light *Entry

	// Dark is the theme for dark pages.
	Dark *Entry

	// Mode is light, dark, or system.
	Mode Mode
}

// Modes.
const (
	// ModeSystem follows the device's light or dark setting.
	ModeSystem Mode = "system"

	// ModeLight is always light.
	ModeLight = Mode(Light)

	// ModeDark is always dark.
	ModeDark = Mode(Dark)
)

// maxID is the longest theme ID a choice may hold.
const maxID = 64

// DefaultChoice returns the site's defaults before an admin changes them.
//
// Returns:
//   - Choice: the system mode with gpsu Light and gpsu Dark.
func DefaultChoice() Choice {
	return Choice{Mode: ModeSystem, Light: LightID, Dark: DarkID}
}

// Valid reports whether gpsu knows the mode. An empty mode is valid. It
// means the site's default.
//
// Returns:
//   - bool: true for "", system, light, or dark.
func (m Mode) Valid() bool {
	return m == "" || m == ModeSystem || m == ModeLight || m == ModeDark
}

// Validate reports a choice gpsu cannot store. It does not check that the
// themes exist. A theme that is gone falls back to the default when a page
// draws.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (c *Choice) Validate() error {
	switch {
	case !c.Mode.Valid():
		return refusal.Newf(ErrInvalid, "the mode must be system, light, or dark")
	case len(c.Light) > maxID || len(c.Dark) > maxID:
		return refusal.Newf(ErrInvalid, "a theme ID is too long")
	default:
		return nil
	}
}
