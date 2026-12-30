// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	controlMocks "github.com/nicholas-fedor/gpsu/internal/control/mocks"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// TestTestFails covers a BMC the test cannot read. The reason names the cause
// and what to check. After a refused login it also says that gpsu waits. A
// server the fleet does not run yet is not running.
func TestTestFails(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	add(t, f, "r730xd")

	refused := "The iDRAC refused gpsu's login. " +
		"Check the login and how many sessions the iDRAC has open. gpsu waits before it logs in again."

	for _, tt := range []struct {
		err  error
		want string
	}{
		{err: lanplus.ErrAuthentication, want: refused},
		{err: fmt.Errorf("%w: %w", lanplus.ErrLoginBackoff, lanplus.ErrAuthentication), want: refused},
		{
			err:  lanplus.ErrTimeout,
			want: "The iDRAC isn't answering. Check its network connection.",
		},
		{err: errBroken, want: "The test couldn't read the iDRAC. gpsu's log has the cause."},
	} {
		session := controlMocks.NewMockSession(t)
		session.EXPECT().Send(mock.Anything, mock.Anything).Return(ipmi.Response{}, tt.err)
		f.fleet.EXPECT().Session("r730xd").Return(session, true).Once()

		_, err := f.service.Test(t.Context(), admin, "r730xd")
		require.ErrorIs(t, err, ErrTest)
		require.ErrorIs(t, err, tt.err, "the caller tells failures apart")
		assert.Equal(t, tt.want, refusal.Sentence(err))
	}

	f.fleet.EXPECT().Session("r730xd").Return(nil, false).Once()
	f.service.stopped("r730xd")

	_, err := f.service.Test(t.Context(), admin, "r730xd")
	require.ErrorIs(t, err, ErrNotRunning)
}
