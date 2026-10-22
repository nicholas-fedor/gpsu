// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dcmi_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// TestGetPowerReading covers the request and response through a real session.
// It also covers a BMC without DCMI, whose refusal is an error.
func TestGetPowerReading(t *testing.T) {
	t.Parallel()

	for _, power := range []*dcmi.PowerReading{fakebmc.R730xdPowerReading(), nil} {
		server, err := fakebmc.Start(fakebmc.Config{
			Power: power,
			Users: []fakebmc.User{{Name: "gpsu", Password: "calvin", Privilege: ipmi.PrivilegeAdministrator}},
		})
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, server.Close()) })

		sess, err := lanplus.Open(t.Context(), lanplus.Config{
			Address: server.Addr(), Username: "gpsu", Password: secret.Secret("calvin"), BMCKey: "",
			CipherSuites: nil, Timeout: 0, Retries: 0, Privilege: 0,
		})
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, sess.Close(context.WithoutCancel(t.Context()))) })

		reading, err := dcmi.GetPowerReading(t.Context(), sess)
		if power == nil {
			require.ErrorIs(t, err, ipmi.ErrCompletionCode)

			continue
		}

		require.NoError(t, err)
		assert.Equal(t, *power, reading)
	}
}
