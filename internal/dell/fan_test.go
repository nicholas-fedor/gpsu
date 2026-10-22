// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dell

import (
	"context"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/mocks"
)

// TestFanCommandBytes covers the exact request of each fan command. Each is
// NetFn 30h, command 30h, and the subcommand data. The bytes must be exact,
// because a wrong byte here silently does nothing on an iDRAC.
func TestFanCommandBytes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		send func(context.Context, ipmi.Sender) error
		name string
		data []byte
	}{
		{name: "manual", send: SetManual, data: []byte{0x01, 0x00}},
		{name: "auto", send: SetAuto, data: []byte{0x01, 0x01}},
		{
			name: "30 percent",
			send: func(ctx context.Context, s ipmi.Sender) error { return SetSpeed(ctx, s, 30) },
			data: []byte{0x02, 0xFF, 0x1E},
		},
		{
			name: "full speed",
			send: func(ctx context.Context, s ipmi.Sender) error { return SetSpeed(ctx, s, MaxPercent) },
			data: []byte{0x02, 0xFF, 0x64},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			sender := mocks.NewMockSender(t)
			sender.EXPECT().
				Send(mock.Anything, ipmi.Request{Data: test.data, NetFn: ipmi.NetFnOEM, Command: 0x30}).
				Return(ipmi.Response{Data: nil, Code: ipmi.CompletionOK}, nil)

			require.NoError(t, test.send(t.Context(), sender))
		})
	}
}

// TestSetSpeedRejectsAbove100 covers a speed the iDRAC cannot take: no request
// is sent.
func TestSetSpeedRejectsAbove100(t *testing.T) {
	t.Parallel()

	require.ErrorIs(t, SetSpeed(t.Context(), mocks.NewMockSender(t), MaxPercent+1), ErrPercent)
}

// TestFanCommandFailure covers an iDRAC that refuses the command: the
// completion code is an error naming the action.
func TestFanCommandFailure(t *testing.T) {
	t.Parallel()

	sender := mocks.NewMockSender(t)
	sender.EXPECT().Send(mock.Anything, mock.Anything).
		Return(ipmi.Response{Data: nil, Code: ipmi.CompletionInvalidCommand}, nil)

	err := SetManual(t.Context(), sender)
	require.ErrorIs(t, err, ipmi.ErrCompletionCode)
	require.ErrorContains(t, err, "set manual fan control")
}
