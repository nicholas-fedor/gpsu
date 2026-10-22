// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"fmt"
	"strconv"

	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// configuredRevision names the configured curve as a revision.
const configuredRevision = "configured"

// Revision reads the revision a rollback runs.
//
// Parameters:
//   - arg: a revision number, or "configured" for the configured curve.
//
// Returns:
//   - int64: the revision, or 0 for the configured curve.
//   - error: [config.ErrInvalidSetting] for anything else.
func Revision(arg string) (int64, error) {
	if arg == configuredRevision {
		return 0, nil
	}

	revision, err := strconv.ParseInt(arg, 10, 64)
	if err != nil || revision <= 0 {
		return 0, fmt.Errorf("%w: revision %q is not a revision number or %q", config.ErrInvalidSetting, arg,
			configuredRevision)
	}

	return revision, nil
}
