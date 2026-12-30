// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package lanplus

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"time"
)

// transport sends datagrams to one BMC and waits for matching replies.
type transport struct {
	// conn is the connected UDP socket.
	conn net.Conn

	// timeout bounds one attempt.
	timeout time.Duration

	// retries is how many times an attempt is repeated after a timeout.
	retries int
}

// maxDatagram is the receive buffer size. RMCP+ packets gpsu exchanges are a
// few hundred bytes at most.
const maxDatagram = 1024

// Transport errors.
var (
	// ErrTimeout reports an exchange with no accepted reply after every
	// attempt.
	ErrTimeout = errors.New("lanplus: no response from BMC")

	// errBuild reports a failure to build the packet for an attempt.
	errBuild = errors.New("lanplus: build packet")
)

// dial opens a UDP socket connected to address.
//
// Parameters:
//   - ctx: cancellation for the dial.
//   - address: the BMC's host and port.
//   - timeout: the per-attempt timeout.
//   - retries: the number of retries after a timeout.
//
// Returns:
//   - *transport: the transport.
//   - error: a dial failure.
func dial(ctx context.Context, address string, timeout time.Duration, retries int) (*transport, error) {
	var dialer net.Dialer

	conn, err := dialer.DialContext(ctx, "udp", address)
	if err != nil {
		return nil, fmt.Errorf("lanplus: dial %s: %w", address, err)
	}

	return &transport{conn: conn, timeout: timeout, retries: retries}, nil
}

// attemptDeadline returns when one attempt gives up.
//
// When the context ends first, its deadline is the read deadline. The read can
// then time out an instant before the context reports itself done. Such a
// timeout counts as the context's.
//
// Parameters:
//   - ctx: cancellation and deadline for the exchange.
//
// Returns:
//   - [time.Time]: the earlier of the attempt timeout and the context deadline.
//   - bool: true when the context deadline is the earlier one.
func (t *transport) attemptDeadline(ctx context.Context) (time.Time, bool) {
	deadline := time.Now().Add(t.timeout)

	ctxDeadline, ok := ctx.Deadline()
	if ok && ctxDeadline.Before(deadline) {
		return ctxDeadline, true
	}

	return deadline, false
}

// await reads replies until accept takes one or the attempt times out.
//
// Parameters:
//   - ctx: cancellation and deadline for the exchange.
//   - buffer: the receive buffer.
//   - accept: reports whether a received datagram is the reply.
//
// Returns:
//   - bool: true when a reply was accepted.
//   - error: the context's error, or a socket failure other than a timeout.
func (t *transport) await(ctx context.Context, buffer []byte, accept func([]byte) bool) (bool, error) {
	deadline, contextEndsFirst := t.attemptDeadline(ctx)

	err := t.conn.SetReadDeadline(deadline)
	if err != nil {
		return false, fmt.Errorf("lanplus: set deadline: %w", err)
	}

	for {
		size, err := t.conn.Read(buffer)

		switch {
		case ctx.Err() != nil:
			return false, fmt.Errorf("lanplus: %w", ctx.Err())
		case errors.Is(err, os.ErrDeadlineExceeded) && contextEndsFirst:
			return false, fmt.Errorf("lanplus: %w", context.DeadlineExceeded)
		case errors.Is(err, os.ErrDeadlineExceeded):
			return false, nil
		case err != nil:
			return false, fmt.Errorf("lanplus: receive: %w", err)
		case accept(buffer[:size]):
			return true, nil
		default:
		}
	}
}

// close releases the socket.
//
// Returns:
//   - error: a failure to close the socket.
func (t *transport) close() error {
	err := t.conn.Close()
	if err != nil {
		return fmt.Errorf("lanplus: close socket: %w", err)
	}

	return nil
}

// exchange sends a packet and returns once accept takes a reply.
//
// build runs for every attempt. A retry can then carry a fresh session
// sequence number. The exchange skips any reply that accept rejects. Such a
// reply might be a late answer to an earlier attempt or a packet that fails
// its integrity check.
//
// Parameters:
//   - ctx: cancellation and deadline for the whole exchange.
//   - build: returns the packet to send for one attempt.
//   - accept: reports whether a received datagram is the reply.
//
// Returns:
//   - error: [ErrTimeout] after the last attempt, the context's error, or a
//     build or socket failure.
func (t *transport) exchange(ctx context.Context, build func() ([]byte, error), accept func([]byte) bool) error {
	woken := make(chan struct{})

	stop := context.AfterFunc(ctx, func() {
		defer close(woken)

		_ = t.conn.SetReadDeadline(time.Now()) //nolint:errcheck // A failed wake-up only delays the timeout.
	})

	// A wake-up that has started is waited for. It would otherwise cut short the
	// next exchange, such as the one that closes the session.
	defer func() {
		if !stop() {
			<-woken
		}
	}()

	buffer := make([]byte, 0, maxDatagram)

	for range t.retries + 1 {
		packet, err := build()
		if err != nil {
			return fmt.Errorf("%w: %w", errBuild, err)
		}

		_, err = t.conn.Write(packet)
		if err != nil {
			return fmt.Errorf("lanplus: send: %w", err)
		}

		received, err := t.await(ctx, buffer[:maxDatagram], accept)
		if received || err != nil {
			return err
		}
	}

	return ErrTimeout
}
