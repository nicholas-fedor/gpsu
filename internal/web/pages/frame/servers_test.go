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

// TestServerAttention covers how urgently each kind of server needs an
// admin. A stopped server, one without readings, and one at its maximum are
// critical. The iDRAC after a handoff is a warning. Passive mode, an
// override, a curve, and a server still waiting need none.
func TestServerAttention(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		server Server
		want   ui.Tone
	}{
		"stopped":    {Server{Name: "a", Problem: "No template.", Kind: "", Running: false}, ui.ToneCritical},
		"unreadable": {Server{Name: "a", Problem: "", Kind: live.ControllerUnreadable, Running: true}, ui.ToneCritical},
		"failed":     {Server{Name: "a", Problem: "", Kind: live.ControllerFailed, Running: true}, ui.ToneCritical},
		"maximum":    {Server{Name: "a", Problem: "", Kind: live.ControllerMaximum, Running: true}, ui.ToneCritical},
		"idrac":      {Server{Name: "a", Problem: "", Kind: live.ControllerIDRAC, Running: true}, ui.ToneWarn},
		"passive":    {Server{Name: "a", Problem: "", Kind: live.ControllerPassive, Running: true}, ui.ToneNormal},
		"override":   {Server{Name: "a", Problem: "", Kind: live.ControllerOverride, Running: true}, ui.ToneNormal},
		"curve":      {Server{Name: "a", Problem: "", Kind: live.ControllerCurve, Running: true}, ui.ToneNormal},
		"waiting":    {Server{Name: "a", Problem: "", Kind: live.ControllerWaiting, Running: true}, ui.ToneNormal},
	} {
		assert.Equal(t, test.want, test.server.Attention(), name)
	}
}

// TestServers covers the server list. Without an inventory it lists the
// running servers in name order. With one it lists every server it keeps. A
// stopped server keeps why it stopped and has no kind. A list that can't be
// read is an error.
func TestServers(t *testing.T) {
	t.Parallel()

	running, err := testFrame(t, nil).Servers(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Server{
		{Name: "r720", Problem: "", Kind: live.ControllerUnreadable, Running: true},
		{Name: "r730xd", Problem: "", Kind: live.ControllerWaiting, Running: true},
	}, running)

	stock := mocks.NewMockInventory(t)
	stock.EXPECT().List(mock.Anything).Return([]inventory.Server{
		{Settings: config.Server{Name: "r640"}, Problem: "No template.", Running: false},
		{Settings: config.Server{Name: "r730xd"}, Problem: "", Running: true},
	}, nil).Once()

	kept, err := testFrame(t, stock).Servers(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Server{
		{Name: "r640", Problem: "No template.", Kind: "", Running: false},
		{Name: "r730xd", Problem: "", Kind: live.ControllerWaiting, Running: true},
	}, kept)

	failing := mocks.NewMockInventory(t)
	failing.EXPECT().List(mock.Anything).Return(nil, errListFailed).Once()

	_, err = testFrame(t, failing).Servers(t.Context())
	require.ErrorIs(t, err, errListFailed)
}

// TestAttention covers the fleet's need for attention. It is the most urgent
// of its servers' needs. A fleet that needs none is normal. A list that can't
// be read is an error.
func TestAttention(t *testing.T) {
	t.Parallel()

	attention, err := testFrame(t, nil).Attention(t.Context())
	require.NoError(t, err)
	assert.Equal(t, ui.ToneCritical, attention, "r720 has no readings")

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
