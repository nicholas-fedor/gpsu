// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pendingTOTP returns a new app's secret for an account.
//
// Parameters:
//   - subject: the account's user.
//   - sealed: its sealed secret.
//   - at: when it was made.
//
// Returns:
//   - *TOTPFactor: the factor.
func pendingTOTP(subject, sealed string, at time.Time) *TOTPFactor {
	return &TOTPFactor{Created: at, Subject: subject, KeyID: "k1", SealedSecret: []byte(sealed)}
}

// TestTOTPFactors covers an account's app. A pending secret is replaced by a
// new one. Confirming it keeps it and replaces the recovery codes. A
// confirmed app is never replaced. Each step and each recovery code is used
// once. Deleting the factors deletes both.
func TestTOTPFactors(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 5_000_000)
			addLocal(t, store, "nick", "admin")

			_, found, err := store.TOTP(t.Context(), "local:nick")
			require.NoError(t, err)
			assert.False(t, found)

			require.NoError(t, store.PutPendingTOTP(t.Context(), pendingTOTP("local:nick", "first", now)))
			require.NoError(t, store.PutPendingTOTP(t.Context(), pendingTOTP("local:nick", "second", now)))
			require.ErrorIs(t, store.ConfirmTOTP(t.Context(), "local:other", 9, now, nil), ErrNotFound)
			require.NoError(t, store.ConfirmTOTP(t.Context(), "local:nick", 9, now, [][]byte{[]byte("a"), []byte("b")}))
			require.ErrorIs(t, store.PutPendingTOTP(t.Context(), pendingTOTP("local:nick", "third", now)), ErrConfirmed)

			factor, found, err := store.TOTP(t.Context(), "local:nick")
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, []byte("second"), factor.SealedSecret)
			assert.Equal(t, uint64(9), factor.LastStep)
			assert.Equal(t, now, factor.Confirmed)

			for step, want := range map[uint64]bool{9: false, 10: true} {
				used, useErr := store.UseTOTPStep(t.Context(), "local:nick", step, now)
				require.NoError(t, useErr)
				assert.Equal(t, want, used, "%+v", step)
			}

			used, err := store.UseRecoveryCode(t.Context(), "local:nick", []byte("a"))
			require.NoError(t, err)
			assert.True(t, used)

			used, err = store.UseRecoveryCode(t.Context(), "local:nick", []byte("a"))
			require.NoError(t, err)
			assert.False(t, used, "a code works once")

			left, err := store.RecoveryCodesLeft(t.Context(), "local:nick")
			require.NoError(t, err)
			assert.Equal(t, 1, left)

			require.NoError(t, store.ResealTOTP(t.Context(), "local:nick", "k2", []byte("resealed")))

			all, err := store.TOTPFactors(t.Context())
			require.NoError(t, err)
			require.Len(t, all, 1)
			assert.Equal(t, "k2", all[0].KeyID)

			require.NoError(t, store.DeleteSecondFactors(t.Context(), "local:nick", "local:nick"))

			_, found, err = store.TOTP(t.Context(), "local:nick")
			require.NoError(t, err)
			assert.False(t, found)

			left, err = store.RecoveryCodesLeft(t.Context(), "local:nick")
			require.NoError(t, err)
			assert.Zero(t, left)
		})
	}
}

// TestSecondFactorsBackUp covers backing up second factors. A snapshot holds
// each app and recovery code. A restore puts them back. The backup's
// recovery codes replace an account's own.
func TestSecondFactorsBackUp(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 5_000_000)
			addLocal(t, store, "nick", "admin")

			require.NoError(t, store.PutPendingTOTP(t.Context(), pendingTOTP("local:nick", "secret", now)))
			require.NoError(t, store.ConfirmTOTP(t.Context(), "local:nick", 9, now, [][]byte{[]byte("a")}))

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			require.Len(t, snapshot.TOTPFactors, 1)
			require.Len(t, snapshot.RecoveryCodes, 1)

			require.NoError(t, store.DeleteSecondFactors(t.Context(), "local:nick", "local:nick"))
			require.NoError(t, store.ReplaceRecoveryCodes(t.Context(), "local:nick", now, [][]byte{[]byte("z")}))
			require.NoError(t, store.Restore(t.Context(), "nick", &snapshot, Sections{Users: true}))

			factor, found, err := store.TOTP(t.Context(), "local:nick")
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, []byte("secret"), factor.SealedSecret)

			used, err := store.UseRecoveryCode(t.Context(), "local:nick", []byte("z"))
			require.NoError(t, err)
			assert.False(t, used, "the backup's codes replace the account's own")

			used, err = store.UseRecoveryCode(t.Context(), "local:nick", []byte("a"))
			require.NoError(t, err)
			assert.True(t, used)
		})
	}
}
