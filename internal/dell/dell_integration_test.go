// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dell_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/dell"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// open starts a fake BMC with an administrator and an operator and logs in
// at the given privilege.
//
// Parameters:
//   - t: the test.
//   - cfg: the fake BMC's settings. Users is filled in.
//   - privilege: the session privilege level to log in at.
//
// Returns:
//   - *lanplus.Session: the session.
//   - *fakebmc.Server: the fake BMC.
func open(t *testing.T, cfg fakebmc.Config, privilege ipmi.Privilege) (*lanplus.Session, *fakebmc.Server) {
	t.Helper()

	cfg.Users = []fakebmc.User{
		{Name: "gpsu", Password: "calvin", Privilege: ipmi.PrivilegeAdministrator},
		{Name: "viewer", Password: "readonly", Privilege: ipmi.PrivilegeOperator},
	}

	server, err := fakebmc.Start(cfg)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, server.Close()) })

	name, password := "gpsu", "calvin"
	if privilege < ipmi.PrivilegeAdministrator {
		name, password = "viewer", "readonly"
	}

	session, err := lanplus.Open(t.Context(), lanplus.Config{
		Address: server.Addr(), Username: name, Password: secret.Secret(password), BMCKey: "",
		CipherSuites: nil, Timeout: 0, Retries: 0, Privilege: privilege,
	})
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, session.Close(context.WithoutCancel(t.Context()))) })

	return session, server
}

// TestFanControl covers the round trip an administrator session makes. It
// takes control and sets a speed. Then it gives control back.
func TestFanControl(t *testing.T) {
	t.Parallel()

	session, server := open(t, fakebmc.Config{}, ipmi.PrivilegeAdministrator)

	require.NoError(t, dell.SetManual(t.Context(), session))
	require.NoError(t, dell.SetSpeed(t.Context(), session, 30))
	assert.Equal(t, fakebmc.FanState{Speed: 30, Manual: true, PCIeCooling: true}, server.Fans())

	require.NoError(t, dell.SetAuto(t.Context(), session))
	assert.False(t, server.Fans().Manual)
}

// TestPCIeCooling covers reading and changing the cooling response.
func TestPCIeCooling(t *testing.T) {
	t.Parallel()

	session, _ := open(t, fakebmc.Config{}, ipmi.PrivilegeAdministrator)

	enabled, err := dell.PCIeCooling(t.Context(), session)
	require.NoError(t, err)
	assert.True(t, enabled)

	require.NoError(t, dell.DisablePCIeCooling(t.Context(), session))

	enabled, err = dell.PCIeCooling(t.Context(), session)
	require.NoError(t, err)
	assert.False(t, enabled)
}

// TestFanControlRefusals covers the two refusals a real iDRAC gives. An
// operator session lacks the privilege. iDRAC9 firmware from 3.30.30.30
// rejects the command outright. Neither looks like success.
func TestFanControlRefusals(t *testing.T) {
	t.Parallel()

	operator, _ := open(t, fakebmc.Config{}, ipmi.PrivilegeOperator)

	var completion *ipmi.CompletionError

	err := dell.SetManual(t.Context(), operator)
	require.ErrorAs(t, err, &completion)
	assert.Equal(t, ipmi.CompletionInsufficientPrivilege, completion.Code)
	assert.True(t, dell.Rejected(err))

	rejecting, server := open(t, fakebmc.Config{RejectDellCommands: true}, ipmi.PrivilegeAdministrator)

	err = dell.SetManual(t.Context(), rejecting)
	require.ErrorIs(t, err, ipmi.ErrCompletionCode)
	assert.True(t, dell.Rejected(err))
	assert.False(t, server.Fans().Manual)
}
