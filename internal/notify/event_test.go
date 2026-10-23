// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSeverity covers naming and reading each severity in any case. It also
// covers a name that is not known.
func TestSeverity(t *testing.T) {
	t.Parallel()

	for _, severity := range []Severity{SeverityInfo, SeverityWarning, SeverityCritical} {
		parsed, err := ParseSeverity(severity.String())
		require.NoError(t, err)
		assert.Equal(t, severity, parsed)
	}

	parsed, err := ParseSeverity("CRITICAL")
	require.NoError(t, err)
	assert.Equal(t, SeverityCritical, parsed)

	_, err = ParseSeverity("loud")
	require.ErrorIs(t, err, ErrSeverity)
	assert.Equal(t, "unknown", Severity(0).String())
}
