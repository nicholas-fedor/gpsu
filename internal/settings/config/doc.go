// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package config holds gpsu's settings: their defaults, the environment
// variables that set them, and their validation.
//
// Every invalid value wraps [ErrInvalidSetting], so the process exits with
// code 2 for it. Flags are bound and applied on top by the flags package.
package config
