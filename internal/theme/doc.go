// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package theme holds gpsu's color themes. A theme is a palette of a few
// colors with optional overrides. gpsu derives every token the web UI uses
// from the palette. It then raises any color that falls short of WCAG 2.2
// contrast and reports what it changed. An override is checked but never
// changed. The package also holds the bundled themes and writes each theme
// as a stylesheet.
package theme
