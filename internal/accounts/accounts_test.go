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
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/accounts/mocks"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// rightPassword is the password of [referenceHash].
const rightPassword = "correct horse battery staple"

// referenceHash is a cheap hash of [rightPassword] from the reference argon2
// command. It keeps tests fast under the race detector.
const referenceHash = "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$QKHrg5tayLGcN+Y0HVPNaBqykOVLUxlMkZycXE1uWRM"

// defaultLimits returns limits that are always the defaults.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *mocks.MockLimits: the limits.
func defaultLimits(t *testing.T) *mocks.MockLimits {
	t.Helper()

	limits := mocks.NewMockLimits(t)
	limits.EXPECT().Limits(mock.Anything).Return(signin.Defaults(), nil).Maybe()

	return limits
}

// newService returns a service whose store holds one account named "admin".
// A mock store keeps it usable inside a synctest bubble.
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

	keep := mocks.NewMockStore(t)
	keep.EXPECT().Account(mock.Anything, "admin").Return(store.Account{
		Subject: "local:admin", Username: "admin", PasswordHash: referenceHash,
	}, true, nil).Maybe()
	keep.EXPECT().Account(mock.Anything, mock.Anything).Return(store.Account{}, false, nil).Maybe()
	keep.EXPECT().User(mock.Anything, "local:admin").Return(store.User{Name: "Admin User"}, true, nil).Maybe()

	service, err := New(&Config{Limits: defaultLimits(t), Store: keep, Owners: nil, Log: nil, Now: nil})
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
	assert.Equal(t, "Admin User", identity.Name)
	assert.Empty(t, identity.GroupRole, "a local account's role is the one set in gpsu")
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

		for range 5 {
			_, err := service.SignIn(t.Context(), "admin", "wrong")
			require.ErrorIs(t, err, ErrRefused)
		}

		_, err := service.SignIn(t.Context(), "admin", rightPassword)

		var throttled *ThrottledError
		require.ErrorAs(t, err, &throttled)
		require.ErrorIs(t, err, ErrThrottled)
		assert.Equal(t, 30*time.Second, throttled.Wait)
		assert.Contains(t, err.Error(), "wait 30s")

		time.Sleep(30 * time.Second)

		_, err = service.SignIn(t.Context(), "admin", "wrong")
		require.ErrorIs(t, err, ErrRefused)

		_, err = service.SignIn(t.Context(), "admin", rightPassword)
		require.ErrorAs(t, err, &throttled)
		assert.Equal(t, time.Minute, throttled.Wait, "the wait doubles")

		time.Sleep(time.Minute)

		_, err = service.SignIn(t.Context(), "admin", rightPassword)
		require.NoError(t, err)

		_, err = service.SignIn(t.Context(), "admin", "wrong")
		require.ErrorIs(t, err, ErrRefused, "a sign-in cleared the failures")

		for range 5 {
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
