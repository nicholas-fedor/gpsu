// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ipmi

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// errNoRoute stands in for a transport failure.
var errNoRoute = errors.New("no route to host")

// fakeSender answers every request with one fixed response and records the
// last request.
type fakeSender struct {
	// err is returned instead of a response when set.
	err error

	// last is the most recent request.
	last Request

	// resp is the response to return.
	resp Response
}

// Send records req and returns the configured response.
//
// Parameters:
//   - ctx: unused.
//   - req: the request to record.
//
// Returns:
//   - Response: the configured response.
//   - error: the configured error.
func (s *fakeSender) Send(_ context.Context, req Request) (Response, error) {
	s.last = req

	return s.resp, s.err
}

// iDRAC8DeviceID is Get Device ID response data shaped like an iDRAC8 on
// firmware 2.86. It reports device 20h, revision 1 with device SDRs, and IPMI
// 2.0. It carries Dell's manufacturer ID 674 (02A2h) and product 0100h. Four
// auxiliary bytes follow.
var iDRAC8DeviceID = []byte{
	0x20, 0x81, 0x02, 0x86, 0x02, 0xBF, 0xA2, 0x02, 0x00, 0x00, 0x01,
	0x00, 0x1E, 0x00, 0x00,
}

// TestGetDeviceID covers the request sent and every parsed field.
func TestGetDeviceID(t *testing.T) {
	t.Parallel()

	sender := &fakeSender{err: nil, last: Request{}, resp: Response{Data: iDRAC8DeviceID, Code: CompletionOK}}

	device, err := GetDeviceID(t.Context(), sender)
	require.NoError(t, err)

	assert.Equal(t, Request{Data: nil, NetFn: NetFnApp, Command: CmdGetDeviceID}, sender.last)
	assert.Equal(t, DeviceID{
		AuxiliaryFirmware:  []byte{0x00, 0x1E, 0x00, 0x00},
		ManufacturerID:     ManufacturerDell,
		ProductID:          0x0100,
		DeviceID:           0x20,
		DeviceRevision:     1,
		FirmwareMajor:      2,
		FirmwareMinor:      0x86,
		IPMIVersion:        0x02,
		AdditionalSupport:  0xBF,
		ProvidesDeviceSDRs: true,
		Updating:           false,
	}, device)
	assert.Equal(t, "2.86", device.FirmwareVersion())
	assert.Equal(t, "2.0", device.IPMIVersionString())
}

// TestDoErrors covers the two failure kinds: no response, and a response whose
// completion code is not success.
func TestDoErrors(t *testing.T) {
	t.Parallel()

	req := Request{Data: nil, NetFn: NetFnApp, Command: CmdGetDeviceID}

	_, err := Do(t.Context(), &fakeSender{err: errNoRoute, last: Request{}, resp: Response{}}, req)
	require.ErrorIs(t, err, errNoRoute)

	_, err = Do(t.Context(), &fakeSender{err: nil, last: Request{}, resp: Response{Data: nil, Code: CompletionNodeBusy}}, req)
	require.ErrorIs(t, err, ErrCompletionCode)

	_, err = GetDeviceID(t.Context(), &fakeSender{err: nil, last: Request{}, resp: Response{Data: []byte{0x20}, Code: CompletionOK}})
	require.ErrorIs(t, err, ErrMalformedMessage)
}

// TestAuthCapabilities covers the request bytes and an iDRAC-like reply that
// supports IPMI v2.0 with a default BMC key.
func TestAuthCapabilities(t *testing.T) {
	t.Parallel()

	req := GetChannelAuthCapabilitiesRequest(PrivilegeAdministrator)
	assert.Equal(t, []byte{0x8E, 0x04}, req.Data)
	assert.Equal(t, CmdGetChannelAuthCapabilities, req.Command)

	caps, err := ParseAuthCapabilities([]byte{0x01, 0x96, 0x04, 0x03, 0x00, 0x00, 0x00, 0x00})
	require.NoError(t, err)
	assert.Equal(t, AuthCapabilities{
		OEMID:        0,
		Channel:      1,
		AuthTypes:    0x16,
		OEMAuxiliary: 0,
		Extended:     true,
		KGSet:        false,
		SupportsV20:  true,
		SupportsV15:  true,
	}, caps)

	_, err = ParseAuthCapabilities([]byte{0x01})
	require.ErrorIs(t, err, ErrMalformedMessage)
}

// TestSetSessionPrivilege covers the request byte and the reported level.
func TestSetSessionPrivilege(t *testing.T) {
	t.Parallel()

	sender := &fakeSender{err: nil, last: Request{}, resp: Response{Data: []byte{0x04}, Code: CompletionOK}}

	level, err := SetSessionPrivilege(t.Context(), sender, PrivilegeAdministrator)
	require.NoError(t, err)
	assert.Equal(t, PrivilegeAdministrator, level)
	assert.Equal(t, []byte{0x04}, sender.last.Data)

	sender.resp = Response{Data: nil, Code: CompletionOK}
	_, err = SetSessionPrivilege(t.Context(), sender, PrivilegeAdministrator)
	require.ErrorIs(t, err, ErrMalformedMessage)

	sender.resp = Response{Data: nil, Code: 0x81}
	_, err = SetSessionPrivilege(t.Context(), sender, PrivilegeAdministrator)
	require.ErrorIs(t, err, ErrCompletionCode)
}

// TestCloseSessionRequest covers the little-endian session ID.
func TestCloseSessionRequest(t *testing.T) {
	t.Parallel()

	req := CloseSessionRequest(0x11223344)

	assert.Equal(t, []byte{0x44, 0x33, 0x22, 0x11}, req.Data)
	assert.Equal(t, CmdCloseSession, req.Command)
}
