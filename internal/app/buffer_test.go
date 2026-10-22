// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gate holds each write until the test lets it through.
type gate struct {
	// open lets one write through for each value sent.
	open chan struct{}

	// out keeps what was written.
	out bytes.Buffer

	// mu guards out.
	mu sync.Mutex
}

// Write waits for the gate, then keeps the record.
//
// Parameters:
//   - record: the record.
//
// Returns:
//   - int: the record's length.
//   - error: always nil.
func (g *gate) Write(record []byte) (int, error) {
	<-g.open

	g.mu.Lock()
	defer g.mu.Unlock()

	return g.out.Write(record)
}

// TestBufferDrops covers a reader that falls behind. Writes never wait. A
// record that does not fit is dropped, and the next record written is
// preceded by a count of the dropped ones.
func TestBufferDrops(t *testing.T) {
	t.Parallel()

	out := &gate{open: make(chan struct{}), out: bytes.Buffer{}, mu: sync.Mutex{}}
	held := newBuffer(out, 1)

	_, err := held.Write([]byte("first\n"))
	require.NoError(t, err)

	require.Eventually(t, func() bool { return len(held.records) == 0 }, 5*time.Second, time.Millisecond,
		"the writer takes the first record and waits at the gate")

	_, _ = held.Write([]byte("second\n"))
	_, _ = held.Write([]byte("dropped\n"))

	close(out.open)
	require.NoError(t, held.Close())

	lines := strings.Split(strings.TrimSpace(out.out.String()), "\n")
	assert.Equal(t, []string{
		"first", `{"level":"warn","missed":1,"message":"Log records dropped"}`, "second",
	}, lines)
}

// TestBufferClose covers closing. Every record held is written first. A
// write after Close is dropped, and a second Close does nothing.
func TestBufferClose(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	held := newBuffer(&out, 10)

	for range 5 {
		_, _ = held.Write([]byte("record\n"))
	}

	require.NoError(t, held.Close())
	assert.Equal(t, 5, strings.Count(out.String(), "record"))

	_, err := held.Write([]byte("late\n"))
	require.NoError(t, err)
	require.NoError(t, held.Close())
	assert.NotContains(t, out.String(), "late")
}
