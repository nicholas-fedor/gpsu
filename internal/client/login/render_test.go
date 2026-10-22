// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package login

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/nicholas-fedor/gpsu/internal/auth"
)

// failing is a writer that always fails.
type failing struct{}

// Write fails.
//
// Returns:
//   - int: 0.
//   - error: always.
func (failing) Write([]byte) (int, error) {
	return 0, errors.New("closed")
}

// TestWriteSignedIn covers the sign-in's result, and a stream that fails.
func TestWriteSignedIn(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, WriteSignedIn(&out, Session{Server: "https://gpsu.example", Name: "Nick", Role: auth.RoleAdmin}))
	assert.Equal(t, "Signed in to https://gpsu.example as Nick (admin).\n", out.String())

	require.Error(t, WriteSignedIn(failing{}, Session{}))
}

// TestWriteSignedOut covers what signing out writes. It covers signing out of
// a server and signing out without a sign-in. A stream that fails is an error.
func TestWriteSignedOut(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, WriteSignedOut(&out, "https://gpsu.example"))
	require.NoError(t, WriteSignedOut(&out, ""))
	assert.Equal(t, "Signed out of https://gpsu.example.\nNot signed in.\n", out.String())

	require.Error(t, WriteSignedOut(failing{}, ""))
}

// TestWritePrompt covers telling the user what to open. Without a link that
// holds the code, they open the page and enter it.
func TestWritePrompt(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, writePrompt(&out, &oauth2.DeviceAuthResponse{
		DeviceCode: "device", UserCode: "ABCD-EFGH", VerificationURI: "https://id.example/device",
	}))
	assert.Equal(t, "Open https://id.example/device and enter the code ABCD-EFGH.\nWaiting for you to approve it.\n",
		out.String())

	require.Error(t, writePrompt(failing{}, &oauth2.DeviceAuthResponse{}))
}
