// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestCounted covers counting things. One takes the singular. None and many
// take the plural.
func TestCounted(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "1 server", Counted(1, "server"))
	assert.Equal(t, "0 servers", Counted(0, "server"))
	assert.Equal(t, "3 servers", Counted(3, "server"))
}
