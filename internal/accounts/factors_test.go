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
		app       bool
		available bool
		require   bool
	}{
		{name: "app", role: "viewer", want: StepCode, app: true, available: true, require: false},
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
				Return(factors.Status{LastUsed: time.Time{}, RecoveryCodes: 0, App: tc.app}, nil)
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
			Return(factors.Status{LastUsed: time.Time{}, RecoveryCodes: 10, App: true}, nil).Maybe()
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
