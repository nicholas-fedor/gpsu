// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package mode

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// failing is a writer that always fails.
type failing struct{}

// Write fails.
//
// Returns:
//   - int: 0.
//   - error: always.
func (failing) Write([]byte) (int, error) {
	return 0, errors.New("closed")
}

// TestWrite covers how each change reads, and a stream that fails.
func TestWrite(t *testing.T) {
	t.Parallel()

	until := time.Date(2026, time.October, 22, 15, 4, 0, 0, time.Local)

	for want, result := range map[string]Result{
		"r730xd follows its curve again.\n":               {Server: "r730xd", Mode: ModeCurve},
		"r730xd's fans are with the iDRAC until 15:04.\n": {Until: until, Server: "r730xd", Mode: ModeIDRAC},
		"r730xd's fans run at 42.5% until 15:04.\n": {
			Until: until, Server: "r730xd", Mode: ModeFixed, Percent: 42.5,
		},
		"Every server's fans are with the iDRAC for 1 hour.\n": {Mode: ModeIDRAC, For: time.Hour},
	} {
		var out bytes.Buffer

		require.NoError(t, Write(&out, result))
		assert.Equal(t, want, out.String())
	}

	require.Error(t, Write(failing{}, Result{}))
}
