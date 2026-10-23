// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"cmp"
	"embed"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
)

// IDs of gpsu's own themes.
const (
	// LightID is gpsu Light.
	LightID = "gpsu-light"

	// DarkID is gpsu Dark.
	DarkID = "gpsu-dark"
)

// bundledFiles holds the themes gpsu ships as gpsu theme files. Each file's
// name without ".json" is its theme's ID.
//
//go:embed bundled/*.json
var bundledFiles embed.FS

// bundled reads the themes gpsu ships once. gpsu's own come first. The rest
// follow by name. Tests read every file, so a file that fails to load stops
// the build's tests rather than a running server.
var bundled = sync.OnceValue(func() []Theme {
	names, err := fs.Glob(bundledFiles, "bundled/*.json")
	if err != nil {
		panic(err)
	}

	themes := make([]Theme, 0, len(names))

	for _, name := range names {
		data, err := bundledFiles.ReadFile(name)
		if err != nil {
			panic(err)
		}

		loaded, err := Decode(data)
		if err != nil {
			panic(name + ": " + err.Error())
		}

		loaded.ID, loaded.Source = strings.TrimSuffix(path.Base(name), ".json"), Builtin
		themes = append(themes, loaded)
	}

	slices.SortFunc(themes, func(a, b Theme) int {
		return cmp.Or(cmp.Compare(rank(a.ID), rank(b.ID)),
			strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})

	return themes
})

// Builtins returns the themes gpsu ships. gpsu Light and gpsu Dark come
// first. The rest follow by name.
//
// Returns:
//   - []Theme: copies of the themes.
func Builtins() []Theme {
	themes := bundled()
	copies := make([]Theme, 0, len(themes))

	for i := range themes {
		copies = append(copies, themes[i].Clone())
	}

	return copies
}

// BuiltinTheme returns a theme gpsu ships.
//
// Parameters:
//   - id: the theme's ID.
//
// Returns:
//   - Theme: a copy of the theme.
//   - bool: false when gpsu ships no theme with the ID.
func BuiltinTheme(id string) (Theme, bool) {
	themes := bundled()

	for i := range themes {
		if themes[i].ID == id {
			return themes[i].Clone(), true
		}
	}

	return Theme{}, false
}

// DefaultID returns the ID of gpsu's own theme of a kind.
//
// Parameters:
//   - kind: light or dark.
//
// Returns:
//   - string: [LightID] or [DarkID].
func DefaultID(kind Kind) string {
	if kind == Dark {
		return DarkID
	}

	return LightID
}

// Clone returns a copy of the theme that shares nothing with it.
//
// Returns:
//   - Theme: the copy.
func (t *Theme) Clone() Theme {
	clone := *t

	clone.Palette = maps.Clone(t.Palette)
	clone.Overrides = maps.Clone(t.Overrides)

	if t.Credit != nil {
		credit := *t.Credit

		clone.Credit = &credit
	}

	return clone
}

// gpsuColors returns the colors of gpsu's own theme of a kind. Every one of
// its tokens is an override. gpsu therefore draws exactly the colors the
// stylesheet falls back to.
//
// Parameters:
//   - kind: light or dark.
//
// Returns:
//   - Colors: a copy of the colors.
func gpsuColors(kind Kind) Colors {
	gpsu, _ := BuiltinTheme(DefaultID(kind))

	return gpsu.Overrides
}

// rank orders gpsu's own themes before the rest.
//
// Parameters:
//   - id: a theme's ID.
//
// Returns:
//   - int: 0 for gpsu Light, 1 for gpsu Dark, and 2 for the rest.
func rank(id string) int {
	switch id {
	case LightID:
		return 0
	case DarkID:
		return 1
	default:
		return 2 //nolint:mnd // After gpsu's two.
	}
}
