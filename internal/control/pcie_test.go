// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPCIeCoolingValidate covers the PCIe cooling choices. Each one gpsu
// knows passes. Any other is refused.
func TestPCIeCoolingValidate(t *testing.T) {
	t.Parallel()

	for _, cooling := range []PCIeCooling{PCIeUnchanged, PCIeEnabled, PCIeDisabled} {
		require.NoError(t, cooling.Validate())
	}

	assert.ErrorIs(t, PCIeCooling("off").Validate(), errPCIeCooling)
}
