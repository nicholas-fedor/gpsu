// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package lanplus

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// fixture is a client and what it uses.
type fixture struct {
	// client is the client.
	client *Client

	// server is the fake BMC.
	server *fakebmc.Server

	// reads counts how many times the password file was read. Each login
	// reads it once.
	reads *atomic.Int32

	// file is the password file.
	file string
}

// rotatedPassword is the password the fake BMC accepts.
const rotatedPassword = "rotated"

// record is one message a client logged.
type record struct {
	// level is the method that logged it. One example is "warn".
	level string

	// msg is the message.
	msg string

	// args are the key-value pairs.
	args []any
}

// records keeps every message a client logs.
type records struct {
	// all are the messages from oldest to newest.
	all []record

	// mu guards all.
	mu sync.Mutex
}

var _ Logger = (*records)(nil)

// Trace keeps a trace message.
//
// Parameters:
//   - ctx: unused.
//   - msg: the message.
//   - args: key-value pairs.
func (r *records) Trace(_ context.Context, msg string, args ...any) { r.add("trace", msg, args) }

// Debug keeps a debug message.
//
// Parameters:
//   - ctx: unused.
//   - msg: the message.
//   - args: key-value pairs.
func (r *records) Debug(_ context.Context, msg string, args ...any) { r.add("debug", msg, args) }

// Info keeps an info message.
//
// Parameters:
//   - ctx: unused.
//   - msg: the message.
//   - args: key-value pairs.
func (r *records) Info(_ context.Context, msg string, args ...any) { r.add("info", msg, args) }

// Warn keeps a warning.
//
// Parameters:
//   - ctx: unused.
//   - msg: the message.
//   - args: key-value pairs.
func (r *records) Warn(_ context.Context, msg string, args ...any) { r.add("warn", msg, args) }

// add keeps one message.
//
// Parameters:
//   - level: the level.
//   - msg: the message.
//   - args: key-value pairs.
func (r *records) add(level, msg string, args []any) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.all = append(r.all, record{level: level, msg: msg, args: args})
}

// messages returns the messages logged at one level from oldest to newest.
//
// Parameters:
//   - level: the level.
//
// Returns:
//   - []string: the messages.
func (r *records) messages(level string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	var messages []string

	for _, entry := range r.all {
		if entry.level == level {
			messages = append(messages, entry.msg)
		}
	}

	return messages
}

// logOf returns the records of a client made by [fileClient].
//
// Parameters:
//   - t: the test.
//   - client: the client.
//
// Returns:
//   - *records: its records.
func logOf(t *testing.T, client *Client) *records {
	t.Helper()

	log, ok := client.log.(*records)
	require.True(t, ok)

	return log
}

// fileClient starts a fake BMC that accepts [rotatedPassword] and a client
// that reads its password from a file. Both stop when the test ends.
//
// Parameters:
//   - t: the test.
//   - password: the file's first contents.
//
// Returns:
//   - fixture: the client and what it uses.
func fileClient(t *testing.T, password string) fixture {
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
	}, &records{all: nil, mu: sync.Mutex{}})
	t.Cleanup(func() { assert.NoError(t, client.Close(context.WithoutCancel(t.Context()))) })

	return fixture{client: client, server: server, reads: reads, file: file}
}

// TestClientRotation covers a password rotated in its file. The BMC refuses
// the old one. The client then waits without logging in again. That way the
// BMC never sees a burst of failed logins. Once the wait ends, the next login
// reads the new password and succeeds.
func TestClientRotation(t *testing.T) {
	t.Parallel()

	fix := fileClient(t, "old")
	client, server, file, reads := fix.client, fix.server, fix.file, fix.reads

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
// each one until it reaches [MaxLoginBackoff].
func TestClientBackoffGrows(t *testing.T) {
	t.Parallel()

	fix := fileClient(t, "wrong")
	client, reads := fix.client, fix.reads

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
// The BMC never sees a login. The client therefore does not wait.
func TestClientUnreadablePassword(t *testing.T) {
	t.Parallel()

	fix := fileClient(t, rotatedPassword)
	client, server, file := fix.client, fix.server, fix.file
	require.NoError(t, os.Remove(file))

	_, err := ipmi.GetDeviceID(t.Context(), client)
	require.ErrorIs(t, err, ErrPassword)
	require.ErrorIs(t, err, os.ErrNotExist)
	assert.Zero(t, client.retryAt)
	assert.Zero(t, server.Opened())
}

// TestClientKeepsAcceptedPassword covers a password file that becomes
// unreadable after a login. A secret manager that is down does this. The next
// login uses the password the BMC last accepted. gpsu can then still hand fan
// control back.
func TestClientKeepsAcceptedPassword(t *testing.T) {
	t.Parallel()

	fix := fileClient(t, rotatedPassword)
	client, server, file, reads := fix.client, fix.server, fix.file, fix.reads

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

	fix := fileClient(t, rotatedPassword)
	client, server, file := fix.client, fix.server, fix.file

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

	fix := fileClient(t, rotatedPassword)
	client, file := fix.client, fix.file

	_, err := ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	require.NoError(t, client.Close(t.Context()))
	require.NoError(t, os.WriteFile(file, []byte("wrong\n"), 0o600))

	client.accepted = "also-wrong"

	_, err = ipmi.GetDeviceID(t.Context(), client)
	require.ErrorIs(t, err, ErrAuthentication)
	assert.NotZero(t, client.retryAt)
}

// unresolvable is a BMC address whose name never resolves. The Go resolver
// rejects a name with a space before it sends a query. No test then waits on
// or reaches a DNS server.
const unresolvable = "no such bmc:623"

// TestClientFallsBackToAddress covers a BMC name that stops resolving, as in
// a DNS outage. The client logs in at the address where it last opened a
// session. gpsu can then still hand fan control back.
func TestClientFallsBackToAddress(t *testing.T) {
	t.Parallel()

	fix := fileClient(t, rotatedPassword)
	client, server := fix.client, fix.server
	log := logOf(t, client)

	_, err := ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	assert.Equal(t, server.Addr(), client.reached)
	require.NoError(t, client.Close(t.Context()))

	client.cfg.Address = unresolvable

	_, err = ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	assert.Equal(t, 2, server.Opened())
	assert.Equal(t, server.Addr(), client.reached)
	assert.Equal(t, []string{"BMC name did not resolve, the last address that answered worked"},
		log.messages("warn"))
}

// TestClientUnresolvedFirst covers a BMC name that does not resolve before
// any session opened. The client has no address to fall back to. The login
// fails with the lookup's error.
func TestClientUnresolvedFirst(t *testing.T) {
	t.Parallel()

	fix := fileClient(t, rotatedPassword)
	client := fix.client

	client.cfg.Address = unresolvable

	_, err := ipmi.GetDeviceID(t.Context(), client)

	_, unresolved := errors.AsType[*net.DNSError](err)
	assert.True(t, unresolved, "%v", err)
	assert.Empty(t, client.reached)
	assert.Zero(t, fix.server.Opened())
}

// TestClientLogs covers what a healthy client logs. Opening a session is info.
// Each exchange is trace. Closing is debug.
func TestClientLogs(t *testing.T) {
	t.Parallel()

	fix := fileClient(t, rotatedPassword)
	client := fix.client
	log := logOf(t, client)

	_, err := ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	require.NoError(t, client.Close(t.Context()))

	assert.Equal(t, []string{"BMC session opened"}, log.messages("info"))
	assert.Equal(t, []string{"IPMI exchange"}, log.messages("trace"))
	assert.Equal(t, []string{"BMC session closed"}, log.messages("debug"))
	assert.Empty(t, log.messages("warn"))
}

// TestClientLogsWarnings covers the warnings: a refused login, a password
// that cannot be read, and a refused new password. Nothing logged holds the
// password or raw bytes such as handshake material. The refused passwords are
// long enough that no temporary path holds them by chance.
func TestClientLogsWarnings(t *testing.T) {
	t.Parallel()

	const (
		refused      = "refused-first-pw"
		refusedLater = "refused-later-pw"
	)

	fix := fileClient(t, refused)
	client, file := fix.client, fix.file
	log := logOf(t, client)

	_, err := ipmi.GetDeviceID(t.Context(), client)
	require.ErrorIs(t, err, ErrAuthentication)

	require.NoError(t, os.WriteFile(file, []byte(rotatedPassword+"\n"), 0o600))

	client.retryAt = time.Time{}

	_, err = ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	require.NoError(t, client.Close(t.Context()))
	require.NoError(t, os.Remove(file))

	_, err = ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	require.NoError(t, client.Close(t.Context()))
	require.NoError(t, os.WriteFile(file, []byte(refusedLater+"\n"), 0o600))

	_, err = ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)

	assert.Equal(t, []string{
		"BMC refused the login, waiting before the next",
		"Password unavailable, using the last accepted one",
		"BMC refused the new password, the last accepted one worked",
	}, log.messages("warn"))

	for _, entry := range log.all {
		rendered := fmt.Sprint(entry.args...)
		for _, password := range []string{refused, rotatedPassword, refusedLater} {
			assert.NotContains(t, rendered, password, entry.msg)
		}

		for _, arg := range entry.args {
			assert.IsNotType(t, []byte(nil), arg, entry.msg)
		}
	}
}

// TestClientLogsUnreachableOnce covers a BMC that does not answer. The first
// failed login is logged. The ones after it are not. A BMC that stays down
// then does not fill the log.
func TestClientLogsUnreachableOnce(t *testing.T) {
	t.Parallel()

	fix := fileClient(t, rotatedPassword)
	client := fix.client
	log := logOf(t, client)

	unused, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	require.NoError(t, err)

	client.cfg.Address = unused.LocalAddr().String()
	require.NoError(t, unused.Close())

	for range 2 {
		_, err := ipmi.GetDeviceID(t.Context(), client)
		require.Error(t, err)
	}

	assert.Equal(t, []string{"BMC login failed"}, log.messages("warn"))
	assert.Zero(t, client.retryAt, "an unanswered login is no refusal")
}

// hanging is a password source that never answers until its context ends. It
// acts like a secret manager that hangs.
type hanging struct{}

// Resolve waits for ctx to end.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - secret.Secret: always "".
//   - error: ctx's error.
func (hanging) Resolve(ctx context.Context) (secret.Secret, error) {
	<-ctx.Done()

	return "", ctx.Err()
}

// TestClientHangingSource covers a password source that hangs once a
// password was accepted. The login falls back to that password after a short
// wait. The wait is well within the time a handback has.
func TestClientHangingSource(t *testing.T) {
	t.Parallel()

	fix := fileClient(t, rotatedPassword)
	client := fix.client

	_, err := ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	require.NoError(t, client.Close(t.Context()))

	client.cfg.Password = hanging{}
	client.fallbackWait = 50 * time.Millisecond

	start := time.Now()

	_, err = ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	assert.Less(t, time.Since(start), 2*time.Second)
	assert.Contains(t, logOf(t, client).messages("warn"), "Password unavailable, using the last accepted one")
}
