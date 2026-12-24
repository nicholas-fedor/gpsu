// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"syscall"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
)

// causeInLog says where to find a cause that has no words of its own.
const causeInLog = "gpsu's log has the cause."

// backupProblem says in plain words why a backup could not be written.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - string: the sentence.
func backupProblem(err error) string {
	switch {
	case errors.Is(err, syscall.ENOSPC):
		return "The disk is full."
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		return "gpsu isn't allowed to write to the backup directory."
	default:
		return causeInLog
	}
}

// bmcProblem says in plain words why a request to an iDRAC failed.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - problem: the sentence that says what went wrong.
//   - fix: the sentence that says what to check, or "" for an unknown
//     failure.
//
//nolint:nonamedreturns // Same-type returns need names.
func bmcProblem(err error) (problem, fix string) {
	_, unresolved := errors.AsType[*net.DNSError](err)
	_, unreachable := errors.AsType[*net.OpError](err)

	switch {
	case errors.Is(err, lanplus.ErrPassword):
		// It comes first. The failure can be the secret manager's own network
		// error.
		return "gpsu couldn't get the password for the iDRAC.", causeInLog
	case unresolved:
		return "The iDRAC's hostname doesn't resolve.", "Check DNS."
	case errors.Is(err, lanplus.ErrPrivilege):
		return "The iDRAC gave gpsu's login too few rights.", "Check the login's IPMI privilege."
	case lanplus.RefusedLogin(err):
		return "The iDRAC refused gpsu's login.", "Check the login and how many sessions the iDRAC has open."
	case errors.Is(err, ipmi.ErrCompletionCode):
		return "The iDRAC refused gpsu's request.", causeInLog
	case unreachable, errors.Is(err, lanplus.ErrTimeout), errors.Is(err, context.DeadlineExceeded):
		return "The iDRAC isn't answering.", "Check its network connection."
	default:
		return causeInLog, ""
	}
}
