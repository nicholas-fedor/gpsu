// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestOneDecimal covers rounding to one decimal. A whole number shows none.
func TestOneDecimal(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "39", OneDecimal(39))
	assert.Equal(t, "76.5", OneDecimal(76.54))
	assert.Equal(t, "77", OneDecimal(76.96))
	assert.Equal(t, "-2.3", OneDecimal(-2.25))
}
