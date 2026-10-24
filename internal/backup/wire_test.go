// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWire covers a backup's file form. Its names are the file format's own.
// Converting back gives the same state.
func TestWire(t *testing.T) {
	t.Parallel()

	file := testFile()
	form := wireOf(&file)

	encoded, err := json.Marshal(form)
	require.NoError(t, err)

	for _, name := range []string{
		`"groupRole"`, `"roleOverride"`, `"secretHash"`, `"updatedBy"`, `"lastUsed"`,
		`"sealedPassword"`, `"keyId"`,
	} {
		assert.Contains(t, string(encoded), name)
	}

	assert.Equal(t, file.Snapshot(), form.snapshot())
}
