// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package owner_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/owner"
	"github.com/nicholas-fedor/gpsu/internal/owner/mocks"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// errBroken is a store failure.
var errBroken = errors.New("broken")

// TestResetFails covers an owner without a local account and a store that
// fails. Neither makes a link.
func TestResetFails(t *testing.T) {
	t.Parallel()

	log := mocks.NewMockLogger(t)
	log.EXPECT().Warn(mock.Anything, mock.Anything, mock.Anything).Maybe()

	keep := mocks.NewMockStore(t)
	keep.EXPECT().Owner(mock.Anything).Return("local:nick", nil)
	keep.EXPECT().RestoreOwner(mock.Anything, "local:nick").Return(store.ErrOwnerTarget).Once()

	service := owner.New(owner.Config{Store: keep, Log: log, Now: time.Now})

	_, err := service.Reset(t.Context(), "https://gpsu.example")
	require.ErrorIs(t, err, owner.ErrNoAccount)

	keep.EXPECT().RestoreOwner(mock.Anything, "local:nick").Return(errBroken).Once()

	_, err = service.Reset(t.Context(), "https://gpsu.example")
	require.ErrorIs(t, err, errBroken)

	keep.EXPECT().RestoreOwner(mock.Anything, "local:nick").Return(nil)
	keep.EXPECT().AccountOf(mock.Anything, "local:nick").Return(store.Account{}, false, nil).Once()

	_, err = service.Reset(t.Context(), "https://gpsu.example")
	require.ErrorIs(t, err, owner.ErrNoAccount)

	keep.EXPECT().AccountOf(mock.Anything, "local:nick").Return(store.Account{Username: "nick"}, true, nil)
	keep.EXPECT().SaveSetupLink(mock.Anything, "local:nick", mock.Anything).Return(errBroken)

	_, err = service.Reset(t.Context(), "https://gpsu.example")
	require.ErrorIs(t, err, errBroken)
}
