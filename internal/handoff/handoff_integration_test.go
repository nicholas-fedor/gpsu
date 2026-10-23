// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package handoff_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/dell"
	"github.com/nicholas-fedor/gpsu/internal/handoff"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// start runs a fake BMC with one administrator until the test ends.
//
// Parameters:
//   - t: the test.
//   - cfg: the fake BMC's settings. Users is filled in.
//
// Returns:
//   - *fakebmc.Server: the fake BMC.
//   - lanplus.Config: a configuration that logs in to it.
func start(t *testing.T, cfg fakebmc.Config) (*fakebmc.Server, lanplus.Config) {
	t.Helper()

	cfg.Users = []fakebmc.User{{Name: "gpsu", Password: "calvin", Privilege: ipmi.PrivilegeAdministrator}}

	server, err := fakebmc.Start(cfg)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, server.Close()) })

	return server, lanplus.Config{
		Address: server.Addr(), Username: "gpsu", Password: secret.Secret("calvin"), BMCKey: "",
		CipherSuites: nil, Timeout: 0, Retries: 0, Privilege: 0,
	}
}

// TestHandoff covers fans held at a manual speed being given back to the
// iDRAC. The handoff's own session is closed afterwards.
func TestHandoff(t *testing.T) {
	t.Parallel()

	server, cfg := start(t, fakebmc.Config{})

	session, err := lanplus.Open(t.Context(), cfg)
	require.NoError(t, err)
	require.NoError(t, dell.SetManual(t.Context(), session))
	require.NoError(t, session.Close(t.Context()))
	require.True(t, server.Fans().Manual)

	result, err := handoff.New().Handoff(t.Context(), cfg)
	require.NoError(t, err)

	assert.Equal(t, handoff.Result{Address: cfg.Address}, result)
	assert.False(t, server.Fans().Manual)
	assert.Zero(t, server.ActiveSessions())
}

// TestHandoffFailures covers a BMC that rejects Dell's commands and a wrong
// password. Both are errors. Neither is a silent success.
func TestHandoffFailures(t *testing.T) {
	t.Parallel()

	server, cfg := start(t, fakebmc.Config{RejectDellCommands: true})

	_, err := handoff.New().Handoff(t.Context(), cfg)
	require.ErrorIs(t, err, ipmi.ErrCompletionCode)
	assert.Zero(t, server.ActiveSessions(), "the session is closed after a refusal")

	cfg.Password = secret.Secret("wrong")

	_, err = handoff.New().Handoff(t.Context(), cfg)
	require.ErrorIs(t, err, lanplus.ErrAuthentication)
}
