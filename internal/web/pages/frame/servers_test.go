// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package frame

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame/mocks"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// errListFailed is a server list that can't be read.
var errListFailed = errors.New("database gone")

// testFrame returns a frame over two running servers, r730xd waiting and
// r720 unreadable, with the inventory given.
//
// Parameters:
//   - t: the test.
//   - stock: the inventory, or nil for none.
//
// Returns:
//   - *Frame: the frame.
func testFrame(t *testing.T, stock Inventory) *Frame {
	t.Helper()

	overrides := mocks.NewMockOverrides(t)
	overrides.EXPECT().Get(mock.Anything).Return(nil).Maybe()

	hub := live.New([]live.Server{{Name: "r730xd"}, {Name: "r720"}})
	hub.Record("r720", &control.Sample{ReadErr: errors.New("timeout")})

	return New(Deps{
		Users: nil, Overrides: overrides, Themes: nil, Live: hub, Configs: control.Configs{}, Inventory: stock,
	})
}

// TestServers covers the server list. Without an inventory it lists the
// running servers in name order. With one it lists every server it keeps. A
// stopped server says why it stopped and is critical. A list that can't be read
// is an error.
func TestServers(t *testing.T) {
	t.Parallel()

	fleet := testFrame(t, nil)

	running, err := fleet.Servers(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Server{
		{Name: "r720", Control: fleet.Control("r720"), Running: true},
		{Name: "r730xd", Control: fleet.Control("r730xd"), Running: true},
	}, running)
	assert.Equal(t, live.ControllerUnreadable, running[0].Control.Kind)

	stock := mocks.NewMockInventory(t)
	stock.EXPECT().List(mock.Anything).Return([]inventory.Server{
		{Settings: config.Server{Name: "r640"}, Problem: "No template.", Running: false},
		{Settings: config.Server{Name: "r730xd"}, Problem: "", Running: true},
	}, nil).Once()

	kept, err := testFrame(t, stock).Servers(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Server{
		{Name: "r640", Control: Control{
			Label: "Stopped", Detail: "No template.", Tone: ui.ToneCritical, Attention: ui.ToneCritical,
		}, Running: false},
		{Name: "r730xd", Control: fleet.Control("r730xd"), Running: true},
	}, kept)

	failing := mocks.NewMockInventory(t)
	failing.EXPECT().List(mock.Anything).Return(nil, errListFailed).Once()

	_, err = testFrame(t, failing).Servers(t.Context())
	require.ErrorIs(t, err, errListFailed)
}

// TestAttention covers the fleet's need for attention. It is the most urgent
// of its servers' needs. That is a warning after a handoff for safety. A fleet
// that needs none is normal. A list that can't be read is an error.
func TestAttention(t *testing.T) {
	t.Parallel()

	attention, err := testFrame(t, nil).Attention(t.Context())
	require.NoError(t, err)
	assert.Equal(t, ui.ToneCritical, attention, "r720 has no readings")

	handed := testFrame(t, nil)
	handed.deps.Live.Record("r720", &control.Sample{
		Mode: control.ModeAuto, Command: control.Command{Reason: control.ReasonInlet},
	})

	attention, err = handed.Attention(t.Context())
	require.NoError(t, err)
	assert.Equal(t, ui.ToneWarn, attention)

	calm := mocks.NewMockInventory(t)
	calm.EXPECT().List(mock.Anything).Return([]inventory.Server{
		{Settings: config.Server{Name: "r730xd"}, Problem: "", Running: true},
	}, nil).Once()

	attention, err = testFrame(t, calm).Attention(t.Context())
	require.NoError(t, err)
	assert.Equal(t, ui.ToneNormal, attention)

	failing := mocks.NewMockInventory(t)
	failing.EXPECT().List(mock.Anything).Return(nil, errListFailed).Once()

	_, err = testFrame(t, failing).Attention(t.Context())
	require.ErrorIs(t, err, errListFailed)
}
