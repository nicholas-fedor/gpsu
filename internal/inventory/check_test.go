// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	controlMocks "github.com/nicholas-fedor/gpsu/internal/control/mocks"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
)

// TestTestFails covers a BMC the test cannot read. The controller's session
// may wait after a refused login. The test then reports that wait. A server
// the fleet does not run yet is not running.
func TestTestFails(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	add(t, f, "r730xd")

	session := controlMocks.NewMockSession(t)
	session.EXPECT().Send(mock.Anything, mock.Anything).Return(ipmi.Response{}, lanplus.ErrLoginBackoff)
	f.fleet.EXPECT().Session("r730xd").Return(session, true).Once()

	_, err := f.service.Test(t.Context(), admin, "r730xd")
	require.ErrorIs(t, err, lanplus.ErrLoginBackoff)

	f.fleet.EXPECT().Session("r730xd").Return(nil, false).Once()
	f.service.stopped("r730xd")

	_, err = f.service.Test(t.Context(), admin, "r730xd")
	require.ErrorIs(t, err, ErrNotRunning)
}
