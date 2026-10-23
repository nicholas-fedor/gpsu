// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package accounts

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/password"
)

// rightPassword is the password of [referenceHash].
const rightPassword = "correct horse battery staple"

// referenceHash is a cheap hash of [rightPassword] from the reference argon2
// command. It keeps tests fast under the race detector.
const referenceHash = "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$QKHrg5tayLGcN+Y0HVPNaBqykOVLUxlMkZycXE1uWRM"

// newService returns a service with one admin account named "admin".
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *Service: the service.
func newService(t *testing.T) *Service {
	t.Helper()

	hash, err := password.Parse(referenceHash)
	require.NoError(t, err)

	service, err := New(&Config{
		Store: nil, Log: nil, Now: nil, Accounts: []Account{{Username: "admin", Role: auth.RoleAdmin, Hash: hash}},
	})
	require.NoError(t, err)

	// The stand-in costs what the account's hash costs. That matches its
	// cost in use.
	service.standIn = hash

	return service
}

// TestSignIn covers signing in. The right password gives the account's identity.
// The username's case and surrounding space do not matter. A wrong password and
// an unknown username are refused alike.
func TestSignIn(t *testing.T) {
	t.Parallel()

	service := newService(t)

	identity, err := service.SignIn(t.Context(), " Admin ", rightPassword)
	require.NoError(t, err)
	assert.Equal(t, "local:admin", identity.Subject)
	assert.Equal(t, auth.LocalIssuer, identity.Issuer)
	assert.Equal(t, "admin", identity.Name)
	assert.Equal(t, auth.RoleAdmin, identity.GroupRole)
	assert.False(t, identity.IssuedAt.IsZero())

	_, err = service.SignIn(t.Context(), "admin", "wrong horse battery staple")
	require.ErrorIs(t, err, ErrRefused)

	_, err = service.SignIn(t.Context(), "nobody", rightPassword)
	require.ErrorIs(t, err, ErrRefused)

	_, err = service.SignIn(t.Context(), strings.Repeat("a", 500), rightPassword)
	require.ErrorIs(t, err, ErrRefused, "an overlong username is refused like any unknown one")

	assert.True(t, service.Known(t.Context(), "ADMIN"))
	assert.False(t, service.Known(t.Context(), "nobody"))
}

// TestSignInThrottle covers the wait after repeated failures. Five failures
// are free. The sixth attempt waits 30 seconds. It waits even with the
// right password. Each later failure doubles the wait. A sign-in clears the
// failures. An unknown username waits the same way.
func TestSignInThrottle(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		service := newService(t)

		for range freeFailures {
			_, err := service.SignIn(t.Context(), "admin", "wrong")
			require.ErrorIs(t, err, ErrRefused)
		}

		_, err := service.SignIn(t.Context(), "admin", rightPassword)

		var throttled *ThrottledError
		require.ErrorAs(t, err, &throttled)
		require.ErrorIs(t, err, ErrThrottled)
		assert.Equal(t, firstWait, throttled.Wait)
		assert.Contains(t, err.Error(), "wait 30s")

		time.Sleep(firstWait)

		_, err = service.SignIn(t.Context(), "admin", "wrong")
		require.ErrorIs(t, err, ErrRefused)

		_, err = service.SignIn(t.Context(), "admin", rightPassword)
		require.ErrorAs(t, err, &throttled)
		assert.Equal(t, 2*firstWait, throttled.Wait, "the wait doubles")

		time.Sleep(2 * firstWait)

		_, err = service.SignIn(t.Context(), "admin", rightPassword)
		require.NoError(t, err)

		_, err = service.SignIn(t.Context(), "admin", "wrong")
		require.ErrorIs(t, err, ErrRefused, "a sign-in cleared the failures")

		for range freeFailures {
			_, err = service.SignIn(t.Context(), "nobody", "wrong")
			require.ErrorIs(t, err, ErrRefused)
		}

		_, err = service.SignIn(t.Context(), "nobody", "wrong")
		require.ErrorIs(t, err, ErrThrottled, "an unknown username waits like a known one")
	})
}

// TestSignInWaitsForHashing covers a sign-in while every hashing slot is
// taken. It waits. It gives up when its context ends.
func TestSignInWaitsForHashing(t *testing.T) {
	t.Parallel()

	service := newService(t)
	for range concurrentHashes {
		service.hashing <- struct{}{}
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := service.SignIn(ctx, "admin", rightPassword)
	require.ErrorIs(t, err, context.Canceled)
}

// TestNewRejects covers accounts New refuses: an invalid username and a
// username used twice.
func TestNewRejects(t *testing.T) {
	t.Parallel()

	_, err := New(&Config{
		Store: nil, Log: nil, Now: nil, Accounts: []Account{{Username: "Admin", Role: auth.RoleAdmin, Hash: password.Hash{}}},
	})
	require.ErrorIs(t, err, ErrUsername)

	_, err = New(&Config{Store: nil, Log: nil, Now: nil, Accounts: []Account{
		{Username: "a", Role: auth.RoleAdmin, Hash: password.Hash{}},
		{Username: "a", Role: auth.RoleViewer, Hash: password.Hash{}},
	}})
	require.ErrorIs(t, err, ErrUsername)
}

// TestCheckUsername covers the username rules.
func TestCheckUsername(t *testing.T) {
	t.Parallel()

	for _, valid := range []string{"a", "admin", "nick.fedor", "ops_1", "x-y", strings.Repeat("a", maxUsername)} {
		require.NoError(t, CheckUsername(valid), valid)
	}

	for _, invalid := range []string{
		"", "Admin", ".admin", "-x", "a b", "local:a", "émile", strings.Repeat("a", maxUsername+1),
	} {
		require.ErrorIs(t, CheckUsername(invalid), ErrUsername, invalid)
	}

	assert.Equal(t, "local:nick", Subject("nick"))
}
