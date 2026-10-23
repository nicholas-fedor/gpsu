// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package config holds gpsu's settings and their defaults. It names the
// environment variables that set them. It also validates them.
//
// Every invalid value wraps [ErrInvalidSetting]. The process then exits with
// code 2 for it. Flags are bound and applied on top by the flags package.
package config
