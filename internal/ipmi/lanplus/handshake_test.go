// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package lanplus

import (
	"io"
	"net"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
)

// TestRaisePrivilegeUnanswered covers a BMC that stops answering before it
// grants the privilege level. The failure is a timeout and not a refusal.
func TestRaisePrivilegeUnanswered(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		console, bmc := net.Pipe()

		// The BMC takes every packet and answers none. It stops once the session
		// closes its end.
		go func() { _, _ = io.Copy(io.Discard, bmc) }()

		session := &Session{
			transport:       &transport{conn: console, timeout: time.Second, retries: 1},
			keys:            rmcpplus.NewSessionKeys(rmcpplus.Suite17, []byte("session integrity key")),
			suite:           rmcpplus.Suite17,
			mu:              sync.Mutex{},
			consoleID:       1,
			bmcID:           2,
			sequence:        0,
			requestSequence: 0,
			tag:             0,
			guid:            ipmi.GUID{},
			privilege:       ipmi.PrivilegeUser,
			closed:          false,
		}

		err := session.raisePrivilege(t.Context(), ipmi.PrivilegeAdministrator)
		require.ErrorIs(t, err, ErrTimeout)
		require.NotErrorIs(t, err, ErrPrivilege)
		assert.Equal(t, ipmi.PrivilegeUser, session.Privilege())
	})
}
