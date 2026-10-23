// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package metrics

import (
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control/mocks"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// errTimeout is a request that got no response.
var errTimeout = errors.New("timed out")

// TestSessionMeasures covers each outcome of a request. Every request is
// timed. A failure is counted by kind. Results and Close pass through.
func TestSessionMeasures(t *testing.T) {
	t.Parallel()

	refused := ipmi.Response{Data: nil, Code: ipmi.CompletionInsufficientPrivilege}

	inner := mocks.NewMockSession(t)
	inner.EXPECT().Send(mock.Anything, mock.Anything).Return(ipmi.Response{Data: nil, Code: ipmi.CompletionOK}, nil).Once()
	inner.EXPECT().Send(mock.Anything, mock.Anything).Return(refused, nil).Once()
	inner.EXPECT().Send(mock.Anything, mock.Anything).Return(ipmi.Response{}, errTimeout).Once()
	inner.EXPECT().Close(mock.Anything).Return(nil).Once()

	instruments := NewInstruments(prometheus.NewRegistry())
	session := instruments.Instrument("r730xd", inner)
	request := ipmi.Request{Data: []byte{0x01, 0x00}, NetFn: ipmi.NetFnOEM, Command: 0x30}

	_, err := session.Send(t.Context(), request)
	require.NoError(t, err)

	resp, err := session.Send(t.Context(), request)
	require.NoError(t, err)
	assert.Equal(t, refused, resp)

	_, err = session.Send(t.Context(), request)
	require.ErrorIs(t, err, errTimeout)
	require.NoError(t, session.Close(t.Context()))

	assert.Equal(t, 1, testutil.CollectAndCount(instruments.duration))
	assert.InDelta(t, 1,
		testutil.ToFloat64(instruments.errors.WithLabelValues("r730xd", "0x30/0x30", kindCompletion)), 0)
	assert.InDelta(t, 1,
		testutil.ToFloat64(instruments.errors.WithLabelValues("r730xd", "0x30/0x30", kindTransport)), 0)
}

// TestInstrumentsForget covers a server that left. Its IPMI series go.
func TestInstrumentsForget(t *testing.T) {
	t.Parallel()

	inner := mocks.NewMockSession(t)
	inner.EXPECT().Send(mock.Anything, mock.Anything).Return(ipmi.Response{}, errTimeout).Once()

	instruments := NewInstruments(prometheus.NewRegistry())
	_, err := instruments.Instrument("r730xd", inner).Send(t.Context(), ipmi.Request{Command: 0x30})
	require.ErrorIs(t, err, errTimeout)

	instruments.Forget("r730xd")

	assert.Zero(t, testutil.CollectAndCount(instruments.duration))
	assert.Zero(t, testutil.CollectAndCount(instruments.errors))
}
