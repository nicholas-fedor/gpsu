// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package owner

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// TestReset covers resetting the owner. Without an owner nothing changes.
// With one, the link sets a new password that signs in. The audit log names
// the command line.
func TestReset(t *testing.T) {
	t.Parallel()

	service, database, log := newService(t)

	_, err := service.Reset(t.Context(), "https://gpsu.example/")
	require.ErrorIs(t, err, ErrNoOwner)

	require.NoError(t, service.Start(t.Context()))

	_, err = service.Complete(t.Context(), setupOf(log.logged()))
	require.NoError(t, err)

	reset, err := service.Reset(t.Context(), "https://gpsu.example/")
	require.NoError(t, err)
	assert.Equal(t, "nick", reset.Username)
	assert.WithinDuration(t, time.Now().Add(accounts.SetupLinkLifetime), reset.Expires, time.Minute)

	linkSecret, found := strings.CutPrefix(reset.URL, "https://gpsu.example/auth/setup/")
	require.True(t, found, reset.URL)

	local, err := accounts.New(&accounts.Config{
		Limits: signin.New(signin.Config{Store: database, Log: nil, Now: nil}), Store: database, Owners: database, Log: nil, Now: nil,
	})
	require.NoError(t, err)

	const newPassword = secret.Secret("a brand new long passphrase")

	_, err = local.CompleteSetup(t.Context(), secret.Secret(linkSecret), newPassword, newPassword)
	require.NoError(t, err)

	identity, err := local.SignIn(t.Context(), "nick", newPassword)
	require.NoError(t, err)
	assert.Equal(t, "local:nick", identity.Subject)

	events, err := database.Events(t.Context(), 10)
	require.NoError(t, err)
	assert.True(t, slices.ContainsFunc(events, func(event store.Event) bool {
		return event.Action == actionReset && event.Actor == store.ActorCommandLine && event.Detail == "nick"
	}), "the audit log records the reset")
}

// TestWriteReset covers the reset's output. It names the owner and the
// link's expiry in UTC. The link stands on its own line.
func TestWriteReset(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, WriteReset(&out, &Reset{
		Expires: time.Date(2026, time.October, 25, 9, 30, 0, 0, time.FixedZone("PDT", -7*60*60)), Username: "nick",
		URL: "https://gpsu.example/auth/setup/SECRET",
	}))
	assert.Equal(t, `gpsu's owner is nick. Their account is enabled and has the admin role.
Open this link to set a new password. It works once until 2026-10-25 16:30 UTC.
https://gpsu.example/auth/setup/SECRET
`, out.String())
}
