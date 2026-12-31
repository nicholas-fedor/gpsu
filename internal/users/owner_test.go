// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/store"
)

// testHash is an Argon2id hash for the owner's local password.
const testHash = "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$a2V5"

// addAdmin adds a local admin account with a password.
//
// Parameters:
//   - t: the test.
//   - fix: the fixture.
//   - username: the account's username.
func (f *fixture) addAdmin(t *testing.T, username string) {
	t.Helper()

	subject := "local:" + username

	require.NoError(t, f.store.CreateAccount(t.Context(), &store.NewAccount{
		Account: store.Account{
			Created: f.now, Changed: f.now, Subject: subject, Username: username, CreatedBy: "setup",
			PasswordHash: "",
		},
		Link: store.SetupLink{
			Created: f.now, Expires: f.now.Add(time.Hour), Subject: subject, SecretHash: []byte(username),
		},
		Name: username, Role: "admin",
	}))
	require.NoError(t, f.store.ChangePassword(t.Context(), subject, testHash, f.now, ""))
}

// TestOwnerProtected covers the owner's account. Another admin cannot revoke
// the owner's logins or tokens or sign them out. The owner can. Nobody can
// demote or disable the owner. Users carry who owns gpsu.
func TestOwnerProtected(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.addAdmin(t, "nick")
	fix.addAdmin(t, "sam")
	require.NoError(t, fix.store.ClaimOwner(t.Context(), "local:nick", fix.now))

	require.ErrorIs(t, fix.service.SignOutEverywhere(t.Context(), "local:sam", "local:nick"), store.ErrOwnerProtected)
	require.ErrorIs(t, fix.service.RevokeLogin(t.Context(), "local:sam", "local:nick", "l1"), store.ErrOwnerProtected)
	require.ErrorIs(t, fix.service.DeleteToken(t.Context(), "local:sam", "local:nick", "t1"), store.ErrOwnerProtected)
	require.NoError(t, fix.service.SignOutEverywhere(t.Context(), "local:nick", "local:nick"))
	require.NoError(t, fix.service.SignOutEverywhere(t.Context(), "local:nick", "local:sam"))

	disabled := true

	_, err := fix.service.Change(t.Context(), "local:nick", "local:nick", Change{Role: nil, Disabled: &disabled})
	require.ErrorIs(t, err, store.ErrOwner)

	owner, err := fix.service.Get(t.Context(), "local:nick")
	require.NoError(t, err)
	assert.True(t, owner.Owner)

	listed, err := fix.service.List(t.Context())
	require.NoError(t, err)

	for _, user := range listed {
		assert.Equal(t, user.Subject == "local:nick", user.Owner, user.Subject)
	}
}

// TestTransferOwner covers handing ownership over. Only the owner may. The
// new owner must be an enabled admin with a local password. The hand-over is
// audited.
func TestTransferOwner(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.addAdmin(t, "nick")
	fix.addAdmin(t, "sam")
	fix.signIn(t, "oidc:jordan", "admin")
	require.NoError(t, fix.store.ClaimOwner(t.Context(), "local:nick", fix.now))

	require.ErrorIs(t, fix.service.TransferOwner(t.Context(), "local:sam", "local:sam"), store.ErrNotOwner)
	require.ErrorIs(t, fix.service.TransferOwner(t.Context(), "local:nick", "oidc:jordan"), store.ErrOwnerTarget)
	require.NoError(t, fix.service.TransferOwner(t.Context(), "local:nick", "local:sam"))

	owner, err := fix.service.Owner(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "local:sam", owner)

	events, err := fix.store.Events(t.Context(), 1)
	require.NoError(t, err)
	assert.Equal(t, actionOwnerChanged, events[0].Action)
}
