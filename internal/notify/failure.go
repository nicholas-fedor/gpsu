// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"context"
	"errors"
	"fmt"
	"net"
)

// sendError is a notification a target did not take. Its message says why
// in plain words. It never holds the target's URL. It wraps the service's
// own error.
type sendError struct {
	// err is the service's own error.
	err error

	// reason says why in plain words, such as "no host named gotify.lan
	// was found".
	reason string
}

// errPrivateAddress reports a private address while the policy refuses
// them.
var errPrivateAddress = fmt.Errorf("%w: private network addresses are off", ErrRefusedAddress)

// failed explains why a target did not take a notification.
//
// Parameters:
//   - err: the service's failure.
//
// Returns:
//   - error: the failure in plain words. It wraps err.
func failed(err error) error {
	return &sendError{err: err, reason: reasonOf(err)}
}

// Error says why the target did not take the notification.
//
// Returns:
//   - string: the reason.
func (e *sendError) Error() string {
	return e.reason
}

// Unwrap returns the service's own error.
//
// Returns:
//   - error: the error.
func (e *sendError) Unwrap() error {
	return e.err
}

// reasonOf says in plain words why a send failed. A refused address, a host
// that does not resolve, a connection that fails, and no answer in time each
// have their own words. Any other failure gives the service's own message.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - string: the reason. It starts in lower case.
func reasonOf(err error) string {
	var (
		dns     *net.DNSError
		dial    *net.OpError
		timeout net.Error
	)

	switch {
	case errors.Is(err, errPrivateAddress):
		return "the delivery rules refuse private network addresses"
	case errors.Is(err, ErrRefusedAddress):
		return "loopback, link-local, and multicast addresses are never allowed"
	case errors.As(err, &dns):
		return "no host named " + dns.Name + " was found"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return "the service didn't answer within 10 seconds"
	case errors.As(err, &dial) && dial.Op == "dial":
		return "the connection to the service failed"
	default:
		return "the service replied: " + innermost(err).Error()
	}
}

// innermost returns the error at the bottom of a chain. An error that wraps
// several follows the last. A service that wraps a fixed error and its cause
// puts the cause last.
//
// Parameters:
//   - err: the error.
//
// Returns:
//   - error: the innermost error.
func innermost(err error) error {
	for {
		switch wrapped := err.(type) { //nolint:errorlint // Each step of the chain is looked at on purpose.
		case interface{ Unwrap() []error }:
			errs := wrapped.Unwrap()
			if len(errs) == 0 {
				return err
			}

			err = errs[len(errs)-1]
		case interface{ Unwrap() error }:
			next := wrapped.Unwrap()
			if next == nil {
				return err
			}

			err = next
		default:
			return err
		}
	}
}
