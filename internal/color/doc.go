// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package color holds sRGB colors and the math gpsu's themes need. It
// measures contrast as WCAG 2.2 defines it. It mixes colors and changes their
// lightness in OKLab as CSS Color Module Level 4 does. Every result fits the
// sRGB gamut.
package color
