// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package accounts

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/accounts/mocks"
	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// TestNextStep covers what a sign-in needs after the password. An app asks
// for its code. An admin without one adds one. Others add one only when the
// limits require it. Without a seal key, nobody adds one. Without second
// factors at all, every sign-in is done.
func TestNextStep(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		role      string
		want      Step
		passkeys  int
		app       bool
		available bool
		require   bool
	}{
		{name: "app", role: "viewer", want: StepCode, app: true, available: true, require: false},
		{name: "passkey", role: "viewer", want: StepCode, app: false, passkeys: 1, available: true, require: false},
		{name: "app without key", role: "admin", want: StepCode, app: true, available: false, require: false},
		{name: "admin", role: "admin", want: StepSetup, app: false, available: true, require: false},
		{name: "operator", role: "operator", want: StepDone, app: false, available: true, require: false},
		{name: "required", role: "operator", want: StepSetup, app: false, available: true, require: true},
		{name: "no key", role: "admin", want: StepDone, app: false, available: false, require: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			keep := mocks.NewMockStore(t)
			keep.EXPECT().User(mock.Anything, "local:nick").
				Return(store.User{Subject: "local:nick", RoleOverride: tc.role}, true, nil).Maybe()

			limits := mocks.NewMockLimits(t)
			set := signin.Defaults()
			set.RequireSecondFactor = tc.require
			limits.EXPECT().Limits(mock.Anything).Return(set, nil).Maybe()

			seconds := mocks.NewMockFactors(t)
			seconds.EXPECT().Status(mock.Anything, "local:nick").
				Return(factors.Status{
					Added: time.Time{}, LastUsed: time.Time{}, RecoveryCodes: 0, Passkeys: tc.passkeys, App: tc.app,
				}, nil)
			seconds.EXPECT().Available().Return(tc.available).Maybe()

			service, err := New(&Config{
				Limits: limits, Store: keep, Owners: nil, Factors: seconds, Log: nil, Now: nil,
			})
			require.NoError(t, err)

			step, err := service.NextStep(t.Context(), "local:nick")
			require.NoError(t, err)
			assert.Equal(t, tc.want, step)
		})
	}

	step, err := newService(t).NextStep(t.Context(), "local:admin")
	require.NoError(t, err)
	assert.Equal(t, StepDone, step, "without second factors, a sign-in is done")
}

// TestVerifyCode covers the second factor's throttle. A right password
// doesn't clear failures while a code follows. Retyping it therefore never
// buys more guesses. Wrong codes count with wrong passwords. A right code
// clears them.
func TestVerifyCode(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		service := newService(t)

		seconds := mocks.NewMockFactors(t)
		seconds.EXPECT().Status(mock.Anything, "local:admin").
			Return(factors.Status{Added: time.Time{}, LastUsed: time.Time{}, RecoveryCodes: 10, App: true}, nil).Maybe()
		seconds.EXPECT().Verify(mock.Anything, "local:admin", "000000").Return("", factors.ErrCode).Maybe()
		seconds.EXPECT().Verify(mock.Anything, "local:admin", "123456").Return(factors.UsedApp, nil).Maybe()

		service.factors = seconds

		for range 4 {
			_, err := service.SignIn(t.Context(), "admin", rightPassword)
			require.NoError(t, err)

			_, err = service.VerifyCode(t.Context(), "local:admin", "000000")
			require.ErrorIs(t, err, factors.ErrCode)
		}

		_, err := service.SignIn(t.Context(), "admin", "wrong")
		require.ErrorIs(t, err, ErrRefused)

		_, err = service.VerifyCode(t.Context(), "local:admin", "123456")
		require.ErrorIs(t, err, ErrThrottled, "four wrong codes and a wrong password make five failures")

		time.Sleep(30 * time.Second)

		used, err := service.VerifyCode(t.Context(), "local:admin", "123456")
		require.NoError(t, err)
		assert.Equal(t, factors.UsedApp, used)

		for range 5 {
			_, err = service.VerifyCode(t.Context(), "local:admin", "000000")
			require.ErrorIs(t, err, factors.ErrCode, "a right code cleared the failures")
		}
	})
}

// TestAddApp covers adding an app from My account. A wrong current password
// is refused before the code is checked. The right one confirms the app and
// returns its recovery codes.
func TestAddApp(t *testing.T) {
	t.Parallel()

	service := newService(t)

	seconds := mocks.NewMockFactors(t)
	seconds.EXPECT().Status(mock.Anything, "local:admin").
		Return(factors.Status{Added: time.Time{}, LastUsed: time.Time{}, RecoveryCodes: 0, App: false}, nil).Maybe()
	seconds.EXPECT().Available().Return(false).Maybe()
	seconds.EXPECT().Confirm(mock.Anything, "local:admin", "123456").Return([]secret.Secret{"K7QF2-MXR9W"}, nil).Once()

	service.factors = seconds

	_, err := service.AddApp(t.Context(), "local:admin", "wrong", "123456")
	require.ErrorIs(t, err, ErrCurrent)

	codes, err := service.AddApp(t.Context(), "local:admin", rightPassword, "123456")
	require.NoError(t, err)
	assert.Equal(t, []secret.Secret{"K7QF2-MXR9W"}, codes)

	_, err = newService(t).AddApp(t.Context(), "local:admin", rightPassword, "123456")
	require.ErrorIs(t, err, ErrNotManaged, "without second factors there is no app to add")
}

// TestCodeGuardedChanges covers new recovery codes and removing the app.
// Each needs a right code first. A wrong code changes nothing.
func TestCodeGuardedChanges(t *testing.T) {
	t.Parallel()

	service := newService(t)

	seconds := mocks.NewMockFactors(t)
	seconds.EXPECT().Verify(mock.Anything, "local:admin", "000000").Return("", factors.ErrCode)
	seconds.EXPECT().Verify(mock.Anything, "local:admin", "123456").Return(factors.UsedApp, nil)
	seconds.EXPECT().NewRecoveryCodes(mock.Anything, "local:admin").Return([]secret.Secret{"A2Z6M-HJ7KD"}, nil).Once()
	seconds.EXPECT().RemoveApp(mock.Anything, "local:admin", "local:admin").Return(nil).Once()

	service.factors = seconds

	_, err := service.NewRecoveryCodes(t.Context(), "local:admin", "000000")
	require.ErrorIs(t, err, factors.ErrCode)

	codes, err := service.NewRecoveryCodes(t.Context(), "local:admin", "123456")
	require.NoError(t, err)
	assert.Equal(t, []secret.Secret{"A2Z6M-HJ7KD"}, codes)

	require.ErrorIs(t, service.RemoveApp(t.Context(), "local:admin", "000000"), factors.ErrCode)
	require.NoError(t, service.RemoveApp(t.Context(), "local:admin", "123456"))

	require.ErrorIs(t, newService(t).RemoveApp(t.Context(), "local:admin", "123456"), ErrNotManaged)
}

// TestRemoveUserFactors covers an admin removing another user's app. The
// owner's app is protected. An admin's own app needs My account's code.
func TestRemoveUserFactors(t *testing.T) {
	t.Parallel()

	service := newService(t)

	owners := mocks.NewMockOwners(t)
	owners.EXPECT().Owner(mock.Anything).Return("local:owner", nil)

	seconds := mocks.NewMockFactors(t)
	seconds.EXPECT().Remove(mock.Anything, "local:admin", "local:sam").Return(nil).Once()

	service.owners, service.factors = owners, seconds

	require.NoError(t, service.RemoveUserFactors(t.Context(), "local:admin", "local:sam"))
	require.ErrorIs(t, service.RemoveUserFactors(t.Context(), "local:admin", "local:owner"), ErrOwnerProtected)
	require.ErrorIs(t, service.RemoveUserFactors(t.Context(), "local:admin", "local:admin"), ErrOwnFactors)
	require.ErrorIs(t, newService(t).RemoveUserFactors(t.Context(), "local:admin", "local:sam"), ErrNotManaged)
}

// TestPasskeyChanges covers adding and removing a passkey from My account.
// Adding checks the password first. Removing checks a code first.
func TestPasskeyChanges(t *testing.T) {
	t.Parallel()

	service := newService(t)

	seconds := mocks.NewMockFactors(t)
	seconds.EXPECT().Status(mock.Anything, "local:admin").
		Return(factors.Status{Added: time.Time{}, LastUsed: time.Time{}, RecoveryCodes: 0, App: false}, nil).Maybe()
	seconds.EXPECT().Available().Return(false).Maybe()

	keys := mocks.NewMockPasskeys(t)
	keys.EXPECT().AddPasskey(mock.Anything, "local:admin", "Laptop", []byte("s"), []byte("r")).
		Return([]secret.Secret{"K7QF2-MXR9W"}, nil).Once()
	seconds.EXPECT().Verify(mock.Anything, "local:admin", "000000").Return("", factors.ErrCode)
	seconds.EXPECT().Verify(mock.Anything, "local:admin", "123456").Return(factors.UsedApp, nil)
	keys.EXPECT().RemovePasskey(mock.Anything, "local:admin", "local:admin", []byte("a")).Return(nil).Once()

	service.factors, service.passkeys = seconds, keys

	_, err := service.AddPasskey(t.Context(), "local:admin", "wrong", "Laptop", []byte("s"), []byte("r"))
	require.ErrorIs(t, err, ErrCurrent)

	codes, err := service.AddPasskey(t.Context(), "local:admin", rightPassword, "Laptop", []byte("s"), []byte("r"))
	require.NoError(t, err)
	assert.Equal(t, []secret.Secret{"K7QF2-MXR9W"}, codes)

	require.ErrorIs(t, service.RemovePasskey(t.Context(), "local:admin", []byte("a"), "000000"), factors.ErrCode)
	require.NoError(t, service.RemovePasskey(t.Context(), "local:admin", []byte("a"), "123456"))
}

// TestPasskeySignIn covers signing in with a passkey. A passkey alone signs
// in to its account. A refused passkey signs nobody in. A passkey as the
// second step clears the username's failures, like a right code.
func TestPasskeySignIn(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		service := newService(t)

		keys := mocks.NewMockPasskeys(t)
		keys.EXPECT().FinishPasskeySignIn(mock.Anything, []byte("s"), []byte("good")).Return("local:admin", nil)
		keys.EXPECT().FinishPasskeySignIn(mock.Anything, []byte("s"), []byte("bad")).Return("", factors.ErrPasskey)
		keys.EXPECT().FinishPasskeySignIn(mock.Anything, []byte("s"), []byte("pending")).Return("local:nobody", nil)
		keys.EXPECT().FinishPasskeyStep(mock.Anything, "local:admin", []byte("s"), []byte("good")).Return(nil)

		service.passkeys = keys

		identity, err := service.SignInWithPasskey(t.Context(), []byte("s"), []byte("good"))
		require.NoError(t, err)
		assert.Equal(t, "local:admin", identity.Subject)
		assert.Equal(t, "Admin User", identity.Name)

		_, err = service.SignInWithPasskey(t.Context(), []byte("s"), []byte("bad"))
		require.ErrorIs(t, err, factors.ErrPasskey)

		_, err = service.SignInWithPasskey(t.Context(), []byte("s"), []byte("pending"))
		require.ErrorIs(t, err, ErrRefused, "an account without a password signs nobody in")

		for range 4 {
			_, err = service.SignIn(t.Context(), "admin", "wrong")
			require.ErrorIs(t, err, ErrRefused)
		}

		require.NoError(t, service.FinishPasskeyStep(t.Context(), "local:admin", []byte("s"), []byte("good")))

		for range 5 {
			_, err = service.SignIn(t.Context(), "admin", "wrong")
			require.ErrorIs(t, err, ErrRefused, "the passkey cleared the failures")
		}

		require.ErrorIs(t, newService(t).FinishPasskeyStep(t.Context(), "local:admin", nil, nil), ErrNotManaged)
	})
}
