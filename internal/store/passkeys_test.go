// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// passkeyOf returns a passkey of an account.
//
// Parameters:
//   - subject: the account's user.
//   - id: its credential ID.
//   - at: when it was added.
//
// Returns:
//   - *Passkey: the passkey.
func passkeyOf(subject, id string, at time.Time) *Passkey {
	return &Passkey{
		Created: at, LastUsed: time.Time{}, Subject: subject, Name: "Laptop", KeyID: "k1", ID: []byte(id),
		SealedCredential: []byte("sealed " + id),
	}
}

// codesLeft counts an account's recovery codes.
//
// Parameters:
//   - t: the test.
//   - store: the store.
//   - subject: the account's user.
//
// Returns:
//   - int: the count.
func codesLeft(t *testing.T, store *Store, subject string) int {
	t.Helper()

	left, err := store.RecoveryCodesLeft(t.Context(), subject)
	require.NoError(t, err)

	return left
}

// TestPasskeyHandles covers an account's WebAuthn user handle. The first
// handle stays. A sign-in finds the account by it.
func TestPasskeyHandles(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			addLocal(t, store, "nick", "admin")

			handle, err := store.PasskeyHandle(t.Context(), "local:nick", []byte("first"))
			require.NoError(t, err)
			assert.Equal(t, []byte("first"), handle)

			handle, err = store.PasskeyHandle(t.Context(), "local:nick", []byte("second"))
			require.NoError(t, err)
			assert.Equal(t, []byte("first"), handle, "an account keeps its handle")

			subject, found, err := store.SubjectOfHandle(t.Context(), []byte("first"))
			require.NoError(t, err)
			assert.True(t, found)
			assert.Equal(t, "local:nick", subject)

			_, found, err = store.SubjectOfHandle(t.Context(), []byte("second"))
			require.NoError(t, err)
			assert.False(t, found)
		})
	}
}

// TestPasskeys covers an account's passkeys. The first one brings recovery
// codes. A second keeps them. A passkey is found by its ID, renamed, and
// resealed. The codes stay while the app or a passkey stays. They go with
// the last of them.
func TestPasskeys(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 5_000_000)
			addLocal(t, store, "nick", "admin")

			require.NoError(t, store.AddPasskey(t.Context(), passkeyOf("local:nick", "a", now), [][]byte{[]byte("c1")}))
			require.NoError(t, store.AddPasskey(t.Context(), passkeyOf("local:nick", "b", now.Add(time.Second)), nil))
			require.Error(t, store.AddPasskey(t.Context(), passkeyOf("local:nick", "a", now), nil),
				"a credential ID is added once")
			assert.Equal(t, 1, codesLeft(t, store, "local:nick"))

			passkeys, err := store.AccountPasskeys(t.Context(), "local:nick")
			require.NoError(t, err)
			require.Len(t, passkeys, 2)
			assert.Equal(t, []byte("a"), passkeys[0].ID)

			require.NoError(t, store.RenamePasskey(t.Context(), "local:nick", []byte("a"), "Phone"))
			require.ErrorIs(t, store.RenamePasskey(t.Context(), "local:other", []byte("a"), "Phone"), ErrNotFound)

			used := now.Add(time.Hour)
			require.NoError(t, store.ResealPasskey(t.Context(), []byte("a"), "k2", []byte("resealed"), used))
			require.NoError(t, store.ResealPasskey(t.Context(), []byte("a"), "k3", []byte("again"), time.Time{}))

			passkey, found, err := store.Passkey(t.Context(), []byte("a"))
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, "Phone", passkey.Name)
			assert.Equal(t, "k3", passkey.KeyID)
			assert.Equal(t, used, passkey.LastUsed, "a new key alone keeps the last use")

			require.NoError(t, store.PutPendingTOTP(t.Context(), pendingTOTP("local:nick", "secret", now)))
			require.NoError(t, store.ConfirmTOTP(t.Context(), "local:nick", 1, now, [][]byte{[]byte("c2")}))

			require.NoError(t, store.DeletePasskey(t.Context(), "local:nick", []byte("a")))
			require.NoError(t, store.DeletePasskey(t.Context(), "local:nick", []byte("b")))
			require.ErrorIs(t, store.DeletePasskey(t.Context(), "local:nick", []byte("b")), ErrNotFound)
			assert.Equal(t, 1, codesLeft(t, store, "local:nick"), "the app keeps the codes")

			require.NoError(t, store.AddPasskey(t.Context(), passkeyOf("local:nick", "c", now), nil))
			require.NoError(t, store.DeleteTOTP(t.Context(), "local:nick"))
			assert.Equal(t, 1, codesLeft(t, store, "local:nick"), "a passkey keeps the codes")

			require.NoError(t, store.DeletePasskey(t.Context(), "local:nick", []byte("c")))
			assert.Zero(t, codesLeft(t, store, "local:nick"), "the codes go with the last factor")

			all, err := store.Passkeys(t.Context())
			require.NoError(t, err)
			assert.Empty(t, all)
		})
	}
}

// TestPasskeysBackUp covers backing up passkeys. A snapshot holds each
// handle and passkey. A restore puts them back. Deleting every second
// factor deletes them.
func TestPasskeysBackUp(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 5_000_000)
			addLocal(t, store, "nick", "admin")

			_, err := store.PasskeyHandle(t.Context(), "local:nick", []byte("handle"))
			require.NoError(t, err)
			require.NoError(t, store.AddPasskey(t.Context(), passkeyOf("local:nick", "a", now), [][]byte{[]byte("c")}))

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			require.Len(t, snapshot.Passkeys, 1)
			require.Len(t, snapshot.PasskeyHandles, 1)

			require.NoError(t, store.DeleteSecondFactors(t.Context(), "local:nick", "local:nick"))

			_, found, err := store.SubjectOfHandle(t.Context(), []byte("handle"))
			require.NoError(t, err)
			assert.False(t, found, "removing every factor removes the handle")

			require.NoError(t, store.Restore(t.Context(), "nick", &snapshot, Sections{Users: true}))

			passkey, found, err := store.Passkey(t.Context(), []byte("a"))
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, []byte("sealed a"), passkey.SealedCredential)

			subject, found, err := store.SubjectOfHandle(t.Context(), []byte("handle"))
			require.NoError(t, err)
			assert.True(t, found)
			assert.Equal(t, "local:nick", subject)
		})
	}
}
