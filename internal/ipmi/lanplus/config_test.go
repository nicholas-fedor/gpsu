// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package lanplus

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
)

// TestWithDefaults covers every default. It checks the RMCP port, the suite
// order, and the timeout. It also checks the retries and the administrator
// privilege level.
func TestWithDefaults(t *testing.T) {
	t.Parallel()

	cfg, suites, err := Config{Address: "idrac.example"}.withDefaults()
	require.NoError(t, err)

	assert.Equal(t, "idrac.example:623", cfg.Address)
	assert.Equal(t, []rmcpplus.CipherSuite{rmcpplus.Suite17, rmcpplus.Suite3}, suites)
	assert.Equal(t, DefaultTimeout, cfg.Timeout)
	assert.Equal(t, DefaultRetries, cfg.Retries)
	assert.Equal(t, ipmi.PrivilegeAdministrator, cfg.Privilege)

	cfg, _, err = Config{Address: "[fd00::1]:6230", Retries: -1}.withDefaults()
	require.NoError(t, err)
	assert.Equal(t, "[fd00::1]:6230", cfg.Address, "an explicit port is kept")
	assert.Zero(t, cfg.Retries, "a negative retry count means none")
}

// TestNextSequenceSkipsZero covers the wrap of the session sequence number,
// since zero marks a packet outside any session.
func TestNextSequenceSkipsZero(t *testing.T) {
	t.Parallel()

	session := &Session{sequence: ^uint32(0)}

	assert.Equal(t, uint32(1), session.nextSequence())
}
