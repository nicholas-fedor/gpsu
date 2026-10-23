// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

// buffer hands log records to a goroutine that writes them. A log write then
// never waits on a slow reader. A full buffer drops records. The next record
// written says how many. Close writes every record still held. It never
// closes the writer. That writer is often the process's standard error.
type buffer struct {
	// out is where records go.
	out io.Writer

	// records hold the records waiting to be written.
	records chan []byte

	// done closes once every record is written.
	done chan struct{}

	// dropped counts the records dropped since the last one written.
	dropped atomic.Int64

	// mu guards closed against writes racing Close.
	mu sync.RWMutex

	// closed reports that Close was called.
	closed bool
}

// newBuffer starts a buffer that writes to out.
//
// Parameters:
//   - out: where records go.
//   - size: how many records it holds before it drops.
//
// Returns:
//   - *buffer: the buffer.
func newBuffer(out io.Writer, size int) *buffer {
	held := &buffer{
		out: out, records: make(chan []byte, size), done: make(chan struct{}), dropped: atomic.Int64{},
		mu: sync.RWMutex{}, closed: false,
	}

	go held.run()

	return held
}

// Close writes every record still held and stops the buffer. Later writes
// are dropped. It is safe to call more than once.
//
// Returns:
//   - error: always nil.
func (b *buffer) Close() error {
	b.mu.Lock()

	if !b.closed {
		b.closed = true
		close(b.records)
	}

	b.mu.Unlock()

	<-b.done

	return nil
}

// Write holds one record without waiting. A full or closed buffer drops it.
//
// Parameters:
//   - record: the record. Write copies it.
//
// Returns:
//   - int: the record's length.
//   - error: always nil.
func (b *buffer) Write(record []byte) (int, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if b.closed {
		b.dropped.Add(1)

		return len(record), nil
	}

	select {
	case b.records <- bytes.Clone(record):
	default:
		b.dropped.Add(1)
	}

	return len(record), nil
}

// run writes records until the buffer closes and empties. A record that
// follows dropped ones is preceded by a record that counts them.
func (b *buffer) run() {
	defer close(b.done)

	for record := range b.records {
		if missed := b.dropped.Swap(0); missed > 0 {
			_, _ = fmt.Fprintf(b.out, `{"level":"warn","missed":%d,"message":"Log records dropped"}`+"\n", missed)
		}

		_, _ = b.out.Write(record) //nolint:errcheck // A record that cannot be written has nowhere else to go.
	}
}
