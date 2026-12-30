// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package lanplus_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Credentials of the fake BMC's accounts.
const (
	// adminName and adminPassword log in as an administrator.
	adminName, adminPassword = "gpsu", "calvin"

	// operatorName and operatorPassword log in as an operator.
	operatorName, operatorPassword = "viewer", "readonly"
)

// testTimeout keeps failing exchanges fast.
const testTimeout = 200 * time.Millisecond

// quiet discards every message a client logs.
type quiet struct{}

// Trace discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (quiet) Trace(context.Context, string, ...any) {}

// Debug discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (quiet) Debug(context.Context, string, ...any) {}

// Info discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (quiet) Info(context.Context, string, ...any) {}

// Warn discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (quiet) Warn(context.Context, string, ...any) {}

// startBMC starts a fake BMC with an administrator and an operator. It stops
// the BMC when the test ends.
//
// Parameters:
//   - t: the test.
//   - cfg: settings to apply over the defaults. Users and Handler are filled
//     in when empty.
//
// Returns:
//   - *fakebmc.Server: the running fake BMC.
func startBMC(t *testing.T, cfg fakebmc.Config) *fakebmc.Server {
	t.Helper()

	if cfg.Users == nil {
		cfg.Users = []fakebmc.User{
			{Name: adminName, Password: adminPassword, Privilege: ipmi.PrivilegeAdministrator},
			{Name: operatorName, Password: operatorPassword, Privilege: ipmi.PrivilegeOperator},
		}
	}

	server, err := fakebmc.Start(cfg)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, server.Close()) })

	return server
}

// adminConfig returns a client configuration for the fake BMC's
// administrator.
//
// Parameters:
//   - server: the fake BMC.
//
// Returns:
//   - lanplus.Config: the configuration.
func adminConfig(server *fakebmc.Server) lanplus.Config {
	return lanplus.Config{
		Address:      server.Addr(),
		Username:     adminName,
		Password:     secret.Secret(adminPassword),
		BMCKey:       "",
		CipherSuites: nil,
		Timeout:      testTimeout,
		Retries:      0,
		Privilege:    0,
	}
}

// TestOpenEachSuite covers a full session for each supported cipher suite.
// Each session completes the handshake and reaches the administrator
// privilege level. It then sends a command and a Close Session the BMC sees.
func TestOpenEachSuite(t *testing.T) {
	t.Parallel()

	for _, suite := range []rmcpplus.CipherSuite{rmcpplus.Suite3, rmcpplus.Suite17} {
		t.Run(suite.String(), func(t *testing.T) {
			t.Parallel()

			server := startBMC(t, fakebmc.Config{})
			cfg := adminConfig(server)
			cfg.CipherSuites = []uint8{suite.ID}

			session, err := lanplus.Open(t.Context(), cfg)
			require.NoError(t, err)

			assert.Equal(t, suite, session.Suite())
			assert.Equal(t, ipmi.PrivilegeAdministrator, session.Privilege())

			device, err := ipmi.GetDeviceID(t.Context(), session)
			require.NoError(t, err)
			assert.Equal(t, ipmi.ManufacturerDell, device.ManufacturerID)
			assert.Equal(t, 1, server.ActiveSessions())

			require.NoError(t, session.Close(t.Context()))
			require.NoError(t, session.Close(t.Context()), "closing twice is harmless")
			assert.Zero(t, server.ActiveSessions())

			_, err = session.Send(t.Context(), ipmi.Request{Data: nil, NetFn: ipmi.NetFnApp, Command: ipmi.CmdGetDeviceID})
			require.ErrorIs(t, err, lanplus.ErrSessionClosed)
		})
	}
}

// TestSuiteFallback covers a BMC that only offers suite 3. The default
// proposal falls back to it. A proposal of suite 17 alone fails with the BMC's
// status.
func TestSuiteFallback(t *testing.T) {
	t.Parallel()

	server := startBMC(t, fakebmc.Config{Suites: []rmcpplus.CipherSuite{rmcpplus.Suite3}})

	session, err := lanplus.Open(t.Context(), adminConfig(server))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, session.Close(context.WithoutCancel(t.Context()))) })
	assert.Equal(t, rmcpplus.Suite3, session.Suite())

	cfg := adminConfig(server)
	cfg.CipherSuites = []uint8{17}

	_, err = lanplus.Open(t.Context(), cfg)

	var status *rmcpplus.StatusError
	require.ErrorAs(t, err, &status)
	assert.Equal(t, rmcpplus.StatusNoCipherSuiteMatch, status.Code)
}

// TestAuthenticationFailures covers every way a login can be refused. None of
// them may leave a session open on the BMC.
func TestAuthenticationFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		configure func(*lanplus.Config)
		wantErr   error
		bmc       fakebmc.Config
		name      string

		// leavesSession marks a failure after which the BMC holds a session
		// the client cannot close. With the wrong BMC key, the client's
		// session keys differ from the BMC's. The BMC then cannot verify a
		// Close Session. It drops the session when it times out.
		leavesSession bool
	}{
		{
			name:      "wrong password",
			configure: func(cfg *lanplus.Config) { cfg.Password = secret.Secret("wrong") },
			wantErr:   lanplus.ErrAuthentication,
		},
		{
			name:      "unknown user",
			configure: func(cfg *lanplus.Config) { cfg.Username = "nobody" },
			wantErr:   rmcpplus.ErrStatus,
		},
		{
			name:          "missing BMC key",
			bmc:           fakebmc.Config{BMCKey: "bmc-key"},
			configure:     func(*lanplus.Config) {},
			wantErr:       lanplus.ErrAuthentication,
			leavesSession: true,
		},
		{
			name: "operator cannot reach administrator",
			configure: func(cfg *lanplus.Config) {
				cfg.Username, cfg.Password = operatorName, secret.Secret(operatorPassword)
			},
			wantErr: lanplus.ErrPrivilege,
		},
		{
			name:      "channel without RMCP+",
			bmc:       fakebmc.Config{DisableRMCPPlus: true},
			configure: func(*lanplus.Config) {},
			wantErr:   lanplus.ErrUnsupportedBMC,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := startBMC(t, test.bmc)
			cfg := adminConfig(server)
			test.configure(&cfg)

			_, err := lanplus.Open(t.Context(), cfg)
			require.ErrorIs(t, err, test.wantErr)

			if !test.leavesSession {
				assert.Zero(t, server.ActiveSessions())
			}
		})
	}
}

// TestTwoKeyLogin covers a BMC with a non-default BMC key (KG). The client
// must use that key to derive the session integrity key.
func TestTwoKeyLogin(t *testing.T) {
	t.Parallel()

	server := startBMC(t, fakebmc.Config{BMCKey: "bmc-key"})
	cfg := adminConfig(server)
	cfg.BMCKey = "bmc-key"

	session, err := lanplus.Open(t.Context(), cfg)
	require.NoError(t, err)

	_, err = ipmi.GetDeviceID(t.Context(), session)
	require.NoError(t, err)
	require.NoError(t, session.Close(t.Context()))
}

// TestRetriesAndTimeouts covers a lost packet that a retry recovers. It also
// covers a silent BMC that times out and closes the session.
func TestRetriesAndTimeouts(t *testing.T) {
	t.Parallel()

	server := startBMC(t, fakebmc.Config{})
	cfg := adminConfig(server)
	cfg.Retries = 2

	session, err := lanplus.Open(t.Context(), cfg)
	require.NoError(t, err)

	server.Drop(1)

	_, err = ipmi.GetDeviceID(t.Context(), session)
	require.NoError(t, err, "one lost packet is retried")

	server.Drop(10)

	_, err = ipmi.GetDeviceID(t.Context(), session)
	require.ErrorIs(t, err, lanplus.ErrTimeout)

	_, err = session.Send(t.Context(), ipmi.Request{Data: nil, NetFn: ipmi.NetFnApp, Command: ipmi.CmdGetDeviceID})
	require.ErrorIs(t, err, lanplus.ErrSessionClosed, "a failed exchange closes the session")
}

// TestCompletionCodesKeepTheSession covers a command the BMC rejects. The
// rejection is an error. The session stays usable.
func TestCompletionCodesKeepTheSession(t *testing.T) {
	t.Parallel()

	server := startBMC(t, fakebmc.Config{})

	session, err := lanplus.Open(t.Context(), adminConfig(server))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, session.Close(context.WithoutCancel(t.Context()))) })

	_, err = ipmi.Do(t.Context(), session, ipmi.Request{Data: nil, NetFn: ipmi.NetFnChassis, Command: 0x01})
	require.ErrorIs(t, err, ipmi.ErrCompletionCode)

	_, err = ipmi.GetDeviceID(t.Context(), session)
	require.NoError(t, err)

	assert.Len(t, server.Handled(), 2)
}

// TestCancellation covers a context canceled while the BMC is silent: the
// exchange returns the context's error without waiting for the timeout.
func TestCancellation(t *testing.T) {
	t.Parallel()

	server := startBMC(t, fakebmc.Config{})
	cfg := adminConfig(server)
	cfg.Timeout = time.Minute

	session, err := lanplus.Open(t.Context(), cfg)
	require.NoError(t, err)

	server.Drop(10)

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	started := time.Now()

	_, err = ipmi.GetDeviceID(ctx, session)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(started), 10*time.Second)
}

// TestClientReconnects covers the client healing after the BMC forgets its
// session. A BMC reset does this. The request that finds out fails. The next
// one opens a new session.
func TestClientReconnects(t *testing.T) {
	t.Parallel()

	guid := ipmi.GUID{1, 2, 3}
	server := startBMC(t, fakebmc.Config{GUID: guid})
	client := lanplus.NewClient(adminConfig(server), quiet{})
	t.Cleanup(func() { assert.NoError(t, client.Close(context.WithoutCancel(t.Context()))) })

	request := ipmi.Request{NetFn: ipmi.NetFnApp, Command: ipmi.CmdGetDeviceID}

	resp, err := client.Send(t.Context(), request)
	require.NoError(t, err)
	assert.Equal(t, guid, resp.GUID)

	server.ExpireSessions()

	resp, err = client.Send(t.Context(), request)
	require.ErrorIs(t, err, lanplus.ErrTimeout)
	assert.Equal(t, guid, resp.GUID, "the session that carried it was the BMC's")

	_, err = client.Send(t.Context(), request)
	require.NoError(t, err)

	assert.Equal(t, 2, server.Opened())

	require.NoError(t, client.Close(t.Context()))
	assert.Zero(t, server.ActiveSessions())
	require.NoError(t, client.Close(t.Context()), "closing an idle client is harmless")
}

// TestClientForgetsGUID covers a login that fails after one that worked. Another BMC may
// have the address by then. The request therefore names no BMC.
func TestClientForgetsGUID(t *testing.T) {
	t.Parallel()

	server := startBMC(t, fakebmc.Config{GUID: ipmi.GUID{1, 2, 3}})
	client := lanplus.NewClient(adminConfig(server), quiet{})
	request := ipmi.Request{NetFn: ipmi.NetFnApp, Command: ipmi.CmdGetDeviceID}

	_, err := client.Send(t.Context(), request)
	require.NoError(t, err)
	require.NoError(t, client.Close(t.Context()))

	server.Drop(1 << 20)

	resp, err := client.Send(t.Context(), request)
	require.Error(t, err)
	assert.Zero(t, resp.GUID)
}

// TestClientClosesFailedSession covers a request cut short by its context.
// The client closes its session on the BMC rather than leaving it open. The
// next request opens a new one.
func TestClientClosesFailedSession(t *testing.T) {
	t.Parallel()

	server := startBMC(t, fakebmc.Config{})
	client := lanplus.NewClient(adminConfig(server), quiet{})
	t.Cleanup(func() { assert.NoError(t, client.Close(context.WithoutCancel(t.Context()))) })

	_, err := ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	require.Equal(t, 1, server.ActiveSessions())

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err = ipmi.GetDeviceID(ctx, client)
	require.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, server.ActiveSessions(), "the session is closed, not dropped")

	_, err = ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)
	assert.Equal(t, 1, server.ActiveSessions())
}

// TestClientCloseUnanswered covers a request cut short by its context at a BMC
// that doesn't answer Close Session either. The request returns within about a
// second of the context's end, however long one attempt may take.
func TestClientCloseUnanswered(t *testing.T) {
	t.Parallel()

	server := startBMC(t, fakebmc.Config{})
	cfg := adminConfig(server)
	cfg.Timeout = time.Minute

	client := lanplus.NewClient(cfg, quiet{})

	_, err := ipmi.GetDeviceID(t.Context(), client)
	require.NoError(t, err)

	server.Drop(1 << 20)

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	started := time.Now()

	_, err = ipmi.GetDeviceID(ctx, client)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.GreaterOrEqual(t, time.Since(started), time.Second, "it waits for the answer to Close Session")
	assert.Less(t, time.Since(started), 5*time.Second)
}

// TestClientOpenFailure covers a client whose login fails: the error reaches
// the caller and nothing is left open.
func TestClientOpenFailure(t *testing.T) {
	t.Parallel()

	server := startBMC(t, fakebmc.Config{})
	cfg := adminConfig(server)
	cfg.Password = secret.Secret("wrong")

	_, err := ipmi.GetDeviceID(t.Context(), lanplus.NewClient(cfg, quiet{}))
	require.ErrorIs(t, err, lanplus.ErrAuthentication)
}

// TestInvalidConfig covers settings rejected before any packet is sent.
func TestInvalidConfig(t *testing.T) {
	t.Parallel()

	tests := map[string]lanplus.Config{
		"no address":        {Address: ""},
		"long user name":    {Address: "127.0.0.1", Username: "a-user-name-longer-than-16"},
		"no password":       {Address: "127.0.0.1"},
		"long password":     {Address: "127.0.0.1", Password: secret.Secret("a-password-longer-than-twenty-bytes")},
		"long BMC key":      {Address: "127.0.0.1", BMCKey: "a-bmc-key-longer-than-twenty-bytes"},
		"unsupported suite": {Address: "127.0.0.1", CipherSuites: []uint8{1}},
	}

	for name, cfg := range tests {
		_, err := lanplus.Open(t.Context(), cfg)
		require.ErrorIs(t, err, lanplus.ErrInvalidConfig, name)
	}
}
