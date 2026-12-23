// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
)

// errOther is a failure without words of its own.
var errOther = errors.New("sdr: record 0x12: bad checksum")

// TestBackupProblem covers why a backup failed. The words never carry the
// error's own text.
func TestBackupProblem(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		// err is the failure.
		err error

		// want is the sentence.
		want string
	}{
		"full disk":           {err: syscall.ENOSPC, want: "The disk is full."},
		"no permission":       {err: fs.ErrPermission, want: "gpsu isn't allowed to write to the backup directory."},
		"read-only directory": {err: syscall.EROFS, want: "gpsu isn't allowed to write to the backup directory."},
		"other":               {err: errOther, want: "gpsu's log has the cause."},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, test.want, backupProblem(fmt.Errorf("backup: write: %w", test.err)))
		})
	}
}

// TestBMCProblem covers why a request to an iDRAC failed and what to check.
// The words never carry the error's own text.
func TestBMCProblem(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		// err is the failure.
		err error

		// problem is what went wrong.
		problem string

		// fix is what to check.
		fix string
	}{
		"hostname": {
			err: &net.OpError{
				Op: "dial", Net: "udp", Source: nil, Addr: nil,
				Err: &net.DNSError{Err: "no such host", Name: "idrac.example", IsNotFound: true},
			},
			problem: "The iDRAC's hostname doesn't resolve.", fix: "Check DNS.",
		},
		"secret manager": {
			err: fmt.Errorf("%w: %w", lanplus.ErrPassword, &net.OpError{
				Op: "dial", Net: "tcp", Source: nil, Addr: nil, Err: syscall.ECONNREFUSED,
			}),
			problem: "gpsu couldn't get the password for the iDRAC.", fix: "gpsu's log has the cause.",
		},
		"privilege": {
			err:     lanplus.ErrPrivilege,
			problem: "The iDRAC gave gpsu's login too few rights.", fix: "Check the login's IPMI privilege.",
		},
		"password": {
			err: lanplus.ErrAuthentication, problem: "The iDRAC refused gpsu's login.",
			fix: "Check the login and how many sessions the iDRAC has open.",
		},
		"wait after a refused login": {
			err:     fmt.Errorf("%w: %w", lanplus.ErrLoginBackoff, lanplus.ErrAuthentication),
			problem: "The iDRAC refused gpsu's login.",
			fix:     "Check the login and how many sessions the iDRAC has open.",
		},
		"refused session": {
			err: rmcpplus.ErrStatus, problem: "The iDRAC refused gpsu's login.",
			fix: "Check the login and how many sessions the iDRAC has open.",
		},
		"refused command": {
			err: ipmi.ErrCompletionCode, problem: "The iDRAC refused gpsu's request.", fix: "gpsu's log has the cause.",
		},
		"no answer": {
			err: lanplus.ErrTimeout, problem: "The iDRAC isn't answering.", fix: "Check its network connection.",
		},
		"deadline": {
			err: context.DeadlineExceeded, problem: "The iDRAC isn't answering.", fix: "Check its network connection.",
		},
		"no route": {
			err:     &net.OpError{Op: "write", Net: "udp", Source: nil, Addr: nil, Err: syscall.EHOSTUNREACH},
			problem: "The iDRAC isn't answering.", fix: "Check its network connection.",
		},
		"other": {err: errOther, problem: "gpsu's log has the cause.", fix: ""},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			problem, fix := bmcProblem(fmt.Errorf("reserve SDR repository: %w", test.err))

			assert.Equal(t, test.problem, problem)
			assert.Equal(t, test.fix, fix)
		})
	}
}
