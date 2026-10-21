// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dell

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/mocks"
)

// TestPCIeCoolingQuery covers the query bytes and both answers, as
// PowerEdge-IPMItools documents them.
func TestPCIeCoolingQuery(t *testing.T) {
	t.Parallel()

	query := ipmi.Request{Data: []byte{0x01, 0x16, 0x05, 0x00, 0x00, 0x00}, NetFn: ipmi.NetFnOEM, Command: 0xCE}

	for answer, want := range map[byte]bool{0x00: true, 0x01: false} {
		sender := mocks.NewMockSender(t)
		sender.EXPECT().Send(mock.Anything, query).Return(ipmi.Response{
			Data: []byte{0x16, 0x05, 0x00, 0x00, 0x00, 0x05, 0x00, answer, 0x00, 0x00}, Code: ipmi.CompletionOK,
		}, nil)

		enabled, err := PCIeCooling(t.Context(), sender)
		require.NoError(t, err)
		assert.Equal(t, want, enabled)
	}
}

// TestPCIeCoolingErrors covers a short answer and a refused query.
func TestPCIeCoolingErrors(t *testing.T) {
	t.Parallel()

	short := mocks.NewMockSender(t)
	short.EXPECT().Send(mock.Anything, mock.Anything).
		Return(ipmi.Response{Data: []byte{0x16}, Code: ipmi.CompletionOK}, nil)

	_, err := PCIeCooling(t.Context(), short)
	require.ErrorIs(t, err, ErrMalformedResponse)

	refused := mocks.NewMockSender(t)
	refused.EXPECT().Send(mock.Anything, mock.Anything).
		Return(ipmi.Response{Data: nil, Code: ipmi.CompletionInvalidCommand}, nil)

	_, err = PCIeCooling(t.Context(), refused)
	require.ErrorIs(t, err, ipmi.ErrCompletionCode)

	require.ErrorIs(t, EnablePCIeCooling(t.Context(), refused), ipmi.ErrCompletionCode)
}

// TestSetPCIeCoolingBytes covers both set requests byte for byte.
func TestSetPCIeCoolingBytes(t *testing.T) {
	t.Parallel()

	for state, set := range map[byte]func(context.Context, ipmi.Sender) error{
		0x00: EnablePCIeCooling, 0x01: DisablePCIeCooling,
	} {
		sender := mocks.NewMockSender(t)
		sender.EXPECT().Send(mock.Anything, ipmi.Request{
			Data:  []byte{0x00, 0x16, 0x05, 0x00, 0x00, 0x00, 0x05, 0x00, state, 0x00, 0x00},
			NetFn: ipmi.NetFnOEM, Command: 0xCE,
		}).Return(ipmi.Response{Data: nil, Code: ipmi.CompletionOK}, nil)

		require.NoError(t, set(t.Context(), sender))
	}
}
