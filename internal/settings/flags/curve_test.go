// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// TestRevision covers the revision a rollback runs. A number names a revision.
// The value "configured" names the configured curve. Anything else is an
// invalid setting.
func TestRevision(t *testing.T) {
	t.Parallel()

	revision, err := Revision("12")
	require.NoError(t, err)
	assert.Equal(t, int64(12), revision)

	revision, err = Revision("configured")
	require.NoError(t, err)
	assert.Zero(t, revision)

	for _, bad := range []string{"0", "-3", "latest", ""} {
		_, err = Revision(bad)
		require.ErrorIs(t, err, config.ErrInvalidSetting, bad)
	}
}
