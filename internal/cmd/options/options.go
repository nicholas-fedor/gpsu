// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package options

import "errors"

// Name is the program name.
//
// It is the cobra root Use value and the prefix of the version line, so both
// stay in step with the installed binary. It lives here rather than beside the
// build metadata because the command layer cannot import two packages that both
// declare the name "version".
const Name = "gpsu"

// ErrInvalidSetting is returned when a flag, environment variable, or settings
// file value fails validation. The process exits with code 2 for it.
var ErrInvalidSetting = errors.New("invalid setting")
