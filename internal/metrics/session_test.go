// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package metrics

import (
	"context"
	"errors"
	"sync"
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

// TestInstrumentsForgetDuringSend covers a server that leaves while its session
// waits for a response. The response comes after the server left or at the same
// moment. The request never brings the server's series back.
func TestInstrumentsForgetDuringSend(t *testing.T) {
	t.Parallel()

	for name, together := range map[string]bool{"response after": false, "response meanwhile": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for range 100 {
				waiting, answer := make(chan struct{}), make(chan struct{})

				inner := mocks.NewMockSession(t)
				inner.EXPECT().Send(mock.Anything, mock.Anything).Run(func(context.Context, ipmi.Request) {
					close(waiting)
					<-answer
				}).Return(ipmi.Response{}, errTimeout)

				instruments := NewInstruments(prometheus.NewRegistry())
				left := instruments.Instrument("r730xd", inner)

				var sending sync.WaitGroup

				sending.Go(func() { _, _ = left.Send(t.Context(), ipmi.Request{Command: 0x30}) })
				<-waiting

				if together {
					close(answer)
					instruments.Forget("r730xd")
				} else {
					instruments.Forget("r730xd")
					close(answer)
				}

				sending.Wait()

				assert.Zero(t, testutil.CollectAndCount(instruments.duration))
				assert.Zero(t, testutil.CollectAndCount(instruments.errors))
			}
		})
	}
}

// TestInstrumentsForget covers a server that left. Its IPMI series go. Its
// session may still hand the fans off. Those requests go unmeasured. A server
// that joins again under the same name is measured.
func TestInstrumentsForget(t *testing.T) {
	t.Parallel()

	inner := mocks.NewMockSession(t)
	inner.EXPECT().Send(mock.Anything, mock.Anything).Return(ipmi.Response{}, errTimeout)

	instruments := NewInstruments(prometheus.NewRegistry())
	left := instruments.Instrument("r730xd", inner)

	_, err := left.Send(t.Context(), ipmi.Request{Command: 0x30})
	require.ErrorIs(t, err, errTimeout)
	require.Equal(t, 1, testutil.CollectAndCount(instruments.errors))

	instruments.Forget("r730xd")

	_, err = left.Send(t.Context(), ipmi.Request{Command: 0x30})
	require.ErrorIs(t, err, errTimeout)
	assert.Zero(t, testutil.CollectAndCount(instruments.duration))
	assert.Zero(t, testutil.CollectAndCount(instruments.errors))

	_, err = instruments.Instrument("r730xd", inner).Send(t.Context(), ipmi.Request{Command: 0x30})
	require.ErrorIs(t, err, errTimeout)
	assert.Equal(t, 1, testutil.CollectAndCount(instruments.duration))
	assert.Equal(t, 1, testutil.CollectAndCount(instruments.errors))
}
