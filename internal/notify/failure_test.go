// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// timeoutError is a network error that timed out.
type timeoutError struct{}

// Error describes it.
//
// Returns:
//   - string: the description.
func (timeoutError) Error() string { return "i/o timeout" }

// Timeout reports that it timed out.
//
// Returns:
//   - bool: true.
func (timeoutError) Timeout() bool { return true }

// Temporary reports that it may pass.
//
// Returns:
//   - bool: true.
func (timeoutError) Temporary() bool { return true }

// TestFailed covers the plain words each kind of failure gets. A refused
// address, a host that does not resolve, no answer in time, and a failed
// connection have their own. Any other failure gives the service's own
// message from the bottom of its chain. A service's fixed error beside its
// cause is skipped. The failure still wraps the
// service's error.
func TestFailed(t *testing.T) {
	t.Parallel()

	refusedByService := errors.New("server responded with Unauthorized (401): bad token")

	for _, test := range []struct {
		err  error
		want string
	}{
		{
			err:  fmt.Errorf("dial: %w", fmt.Errorf("%w: 192.0.2.1", errPrivateAddress)),
			want: "the delivery rules refuse private network addresses",
		},
		{
			err:  fmt.Errorf("%w: 127.0.0.1", ErrRefusedAddress),
			want: "loopback, link-local, and multicast addresses are never allowed",
		},
		{
			err: fmt.Errorf("post: %w", &net.DNSError{
				Err: "no such host", Name: "gotify.lan", Server: "", IsTimeout: false, IsTemporary: false,
				IsNotFound: true, UnwrapErr: nil,
			}),
			want: "no host named gotify.lan was found",
		},
		{err: fmt.Errorf("post: %w", context.DeadlineExceeded), want: "the service didn't answer within 10 seconds"},
		{err: fmt.Errorf("post: %w", timeoutError{}), want: "the service didn't answer within 10 seconds"},
		{
			err:  &net.OpError{Op: "dial", Net: "tcp", Source: nil, Addr: nil, Err: errors.New("connection refused")},
			want: "the connection to the service failed",
		},
		{
			err: errors.Join(fmt.Errorf("gotify: %w: %w", errors.New("failed to send notification to Gotify"),
				fmt.Errorf("client error (401): %w", refusedByService))),
			want: "the service replied: server responded with Unauthorized (401): bad token",
		},
	} {
		got := failed(test.err)
		assert.Equal(t, test.want, got.Error())
		require.ErrorIs(t, got, test.err, "the service's error is kept")
	}
}
