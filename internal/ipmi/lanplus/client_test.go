// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package lanplus

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// rotatedPassword is the password the fake BMC accepts.
const rotatedPassword = "rotated"

// fileClient starts a fake BMC that accepts [rotatedPassword] and a client
// that reads its password from a file. Both stop when the test ends.
//
// Parameters:
//   - t: the test.
//   - password: the file's first contents.
//
// Returns:
//   - *Client: the client.
//   - *fakebmc.Server: the fake BMC.
//   - string: the password file.
//   - *atomic.Int32: how many times the file was read, one for each login.
func fileClient(t *testing.T, password string) (*Client, *fakebmc.Server, string, *atomic.Int32) {
	t.Helper()

	server, err := fakebmc.Start(fakebmc.Config{
		Users: []fakebmc.User{{Name: "gpsu", Password: rotatedPassword, Privilege: ipmi.PrivilegeAdministrator}},
	})
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, server.Close()) })

	file := filepath.Join(t.TempDir(), "password")
	require.NoError(t, os.WriteFile(file, []byte(password+"\n"), 0o600))

	reads := &atomic.Int32{}
	read := func(name string) ([]byte, error) {
		reads.Add(1)

		return os.ReadFile(name)
	}

	client := NewClient(Config{
		Address: server.Addr(), Username: "gpsu", Password: secret.File{Read: read, Path: file}, BMCKey: "",
		CipherSuites: nil, Timeout: 200 * time.Millisecond, Retries: 0, Privilege: 0,
	})
	t.Cleanup(func() { assert.NoError(t, client.Close(t.Context())) })

	return client, server, file, reads
}

// TestClientRotation covers a password rotated in its file. The BMC refuses
// the old one. The client then waits without logging in again, so the BMC
// never sees a burst of failed logins. Once the wait ends, the next login
// reads the new password and succeeds.
func TestClientRotation(t *testing.T) {
	t.Parallel()

	client, server, file, reads := fileClient(t, "old")

	before := time.Now()

	_, err := ipmi.GetDeviceID(t.Context(), client)
	require.ErrorIs(t, err, ErrAuthentication)
	assert.Equal(t, int32(1), reads.Load())
	assert.WithinRange(t, client.retryAt, before.Add(LoginBackoff), time.Now().Add(LoginBackoff))

	require.NoError(t, os.WriteFile(file, []byte(rotatedPassword+"\n"), 0o600))

	_, err = ipmi.GetDeviceID(t.Context(), client)
	require.ErrorIs(t, err, ErrLoginBackoff, "no login runs during the wait")
	require.ErrorIs(t, err, ErrAuthentication, "the wait names the refusal")
	assert.Equal(t, int32(1), reads.Load())

	client.retryAt = time.Now()

	_, err = ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	assert.Equal(t, int32(2), reads.Load())
	assert.Equal(t, 1, server.ActiveSessions())
	assert.Equal(t, LoginBackoff, client.backoff, "a login ends the wait")
	assert.Zero(t, client.retryAt)
	assert.NoError(t, client.refused)
}

// TestClientBackoffGrows covers repeated refusals. The wait doubles after
// each one, up to [MaxLoginBackoff].
func TestClientBackoffGrows(t *testing.T) {
	t.Parallel()

	client, _, _, reads := fileClient(t, "wrong")

	waits := make([]time.Duration, 0, 6)

	for range 6 {
		client.retryAt = time.Time{}
		waits = append(waits, client.backoff)

		_, err := ipmi.GetDeviceID(t.Context(), client)
		require.ErrorIs(t, err, ErrAuthentication)
	}

	minute := time.Minute
	assert.Equal(t, []time.Duration{minute, 2 * minute, 4 * minute, 8 * minute, 16 * minute, 16 * minute}, waits)
	assert.Equal(t, MaxLoginBackoff, client.backoff)
	assert.Equal(t, int32(6), reads.Load())
}

// TestClientUnreadablePassword covers a password file that cannot be read.
// The BMC never sees a login, so the client does not wait.
func TestClientUnreadablePassword(t *testing.T) {
	t.Parallel()

	client, server, file, _ := fileClient(t, rotatedPassword)
	require.NoError(t, os.Remove(file))

	_, err := ipmi.GetDeviceID(t.Context(), client)
	require.ErrorIs(t, err, os.ErrNotExist)
	assert.Zero(t, client.retryAt)
	assert.Zero(t, server.Opened())
}

// TestClientKeepsAcceptedPassword covers a password file that becomes
// unreadable after a login, such as while a secret manager is down. The next
// login uses the password the BMC last accepted, so gpsu can still hand fan
// control back.
func TestClientKeepsAcceptedPassword(t *testing.T) {
	t.Parallel()

	client, server, file, reads := fileClient(t, rotatedPassword)

	_, err := ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	require.NoError(t, client.Close(t.Context()))
	require.NoError(t, os.Remove(file))

	_, err = ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	assert.Equal(t, int32(2), reads.Load())
	assert.Equal(t, 2, server.Opened())
}

// TestClientFallsBack covers a password file that changes before the BMC
// does. The BMC refuses the new password. The client logs in with the one it
// last accepted and does not wait.
func TestClientFallsBack(t *testing.T) {
	t.Parallel()

	client, server, file, _ := fileClient(t, rotatedPassword)

	_, err := ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	require.NoError(t, client.Close(t.Context()))
	require.NoError(t, os.WriteFile(file, []byte("not-yet-on-the-bmc\n"), 0o600))

	_, err = ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	assert.Equal(t, 2, server.Opened())
	assert.Zero(t, client.retryAt)
	assert.Equal(t, secret.Secret(rotatedPassword), client.accepted)
}

// TestClientFallbackRefused covers a BMC that refuses both the new password
// and the one it last accepted. The client waits as after any refusal and
// reports the new password's refusal.
func TestClientFallbackRefused(t *testing.T) {
	t.Parallel()

	client, _, file, _ := fileClient(t, rotatedPassword)

	_, err := ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	require.NoError(t, client.Close(t.Context()))
	require.NoError(t, os.WriteFile(file, []byte("wrong\n"), 0o600))

	client.accepted = "also-wrong"

	_, err = ipmi.GetDeviceID(t.Context(), client)
	require.ErrorIs(t, err, ErrAuthentication)
	assert.NotZero(t, client.retryAt)
}
