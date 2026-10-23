// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ipmi

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCompletionCodeString covers named codes and each Table 5-2 range.
func TestCompletionCodeString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		want string
		code CompletionCode
	}{
		{code: CompletionOK, want: "command completed normally (0x00)"},
		{code: CompletionInsufficientPrivilege, want: "insufficient privilege level (0xD4)"},
		{code: 0x05, want: "device-specific error (0x05)"},
		{code: 0x81, want: "command-specific error (0x81)"},
		{code: 0xE0, want: "reserved completion code (0xE0)"},
	}

	for _, test := range tests {
		t.Run(test.want, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, test.want, test.code.String())
		})
	}
}

// TestCompletionError covers the message. It also checks that every
// completion error matches the sentinel however it is wrapped.
func TestCompletionError(t *testing.T) {
	t.Parallel()

	err := fmt.Errorf("set fan speed: %w", &CompletionError{NetFn: NetFnOEM, Command: 0x30, Code: CompletionInvalidCommand})

	require.ErrorIs(t, err, ErrCompletionCode)
	assert.Contains(t, err.Error(), "netfn 0x30 command 0x30: invalid command (0xC1)")

	var completion *CompletionError
	require.ErrorAs(t, err, &completion)
	assert.Equal(t, CompletionInvalidCommand, completion.Code)
	assert.NotErrorIs(t, errors.New("other"), ErrCompletionCode)
}

// TestNetFn covers the request and response forms of a network function.
func TestNetFn(t *testing.T) {
	t.Parallel()

	assert.Equal(t, NetFn(0x07), NetFnApp.Response())
	assert.True(t, NetFnApp.Response().IsResponse())
	assert.False(t, NetFnOEM.IsResponse())
}

// TestPrivilege covers the role byte: the lookup bit is ignored and reserved
// levels are named by value.
func TestPrivilege(t *testing.T) {
	t.Parallel()

	assert.Equal(t, PrivilegeAdministrator, Privilege(0x14).Level())
	assert.Equal(t, "administrator", Privilege(0x14).String())
	assert.Equal(t, "reserved privilege 0x0A", Privilege(0x0A).String())
}
