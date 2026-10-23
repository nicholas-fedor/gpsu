// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ipmi

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEncodeRequestGolden covers the exact bytes of known requests. They are
// worked out by hand from IPMI v2.0 rev 1.1 §13.8. The Dell manual-mode
// command does nothing on an iDRAC if its network function is wrong. This
// test pins its bytes for that reason.
func TestEncodeRequestGolden(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		want     []byte
		req      Request
		sequence uint8
	}{
		{
			name:     "get device id",
			req:      Request{Data: nil, NetFn: NetFnApp, Command: CmdGetDeviceID},
			sequence: 1,
			want:     []byte{0x20, 0x18, 0xC8, 0x81, 0x04, 0x01, 0x7A},
		},
		{
			name:     "dell manual fan mode",
			req:      Request{Data: []byte{0x01, 0x00}, NetFn: NetFnOEM, Command: 0x30},
			sequence: 1,
			want:     []byte{0x20, 0xC0, 0x20, 0x81, 0x04, 0x30, 0x01, 0x00, 0x4A},
		},
		{
			name:     "sequence wraps to 6 bits",
			req:      Request{Data: nil, NetFn: NetFnApp, Command: CmdGetDeviceID},
			sequence: 0x41,
			want:     []byte{0x20, 0x18, 0xC8, 0x81, 0x04, 0x01, 0x7A},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, test.want, EncodeRequest(test.req, test.sequence))
		})
	}
}

// TestRequestRoundTrip covers the fake BMC's view of a request: whatever the
// client encodes, the server decodes to the same fields.
func TestRequestRoundTrip(t *testing.T) {
	t.Parallel()

	req := Request{Data: []byte{0x02, 0xFF, 0x1E}, NetFn: NetFnOEM, Command: 0x30}

	header, decoded, err := DecodeRequest(EncodeRequest(req, 9))
	require.NoError(t, err)

	assert.Equal(t, Header{NetFn: NetFnOEM, Command: 0x30, Sequence: 9}, header)
	assert.Equal(t, req, decoded)
}

// TestResponseRoundTrip covers a response built by the fake BMC and read by the
// client. It includes the response network function.
func TestResponseRoundTrip(t *testing.T) {
	t.Parallel()

	header := Header{NetFn: NetFnApp, Command: CmdGetDeviceID, Sequence: 5}
	resp := Response{Data: []byte{0x20, 0x81}, Code: CompletionOK}

	gotHeader, gotResp, err := DecodeResponse(EncodeResponse(header, resp))
	require.NoError(t, err)

	assert.Equal(t, Header{NetFn: NetFnApp.Response(), Command: CmdGetDeviceID, Sequence: 5}, gotHeader)
	assert.Equal(t, resp, gotResp)
}

// TestDecodeRejectsMalformed covers each way a message can be malformed. These
// bytes arrive from the network.
func TestDecodeRejectsMalformed(t *testing.T) {
	t.Parallel()

	request := EncodeRequest(Request{Data: nil, NetFn: NetFnApp, Command: CmdGetDeviceID}, 1)
	response := EncodeResponse(
		Header{NetFn: NetFnApp, Command: CmdGetDeviceID, Sequence: 1},
		Response{Data: nil, Code: CompletionOK},
	)

	badHeader := append([]byte(nil), response...)
	badHeader[offsetHeaderChecksum]++

	badData := append([]byte(nil), response...)
	badData[len(badData)-1]++

	tests := []struct {
		decode  func([]byte) error
		name    string
		message []byte
	}{
		{name: "short response", message: response[:4], decode: decodeResponseErr},
		{name: "header checksum", message: badHeader, decode: decodeResponseErr},
		{name: "data checksum", message: badData, decode: decodeResponseErr},
		{name: "request as response", message: request, decode: decodeResponseErr},
		{name: "response as request", message: response, decode: decodeRequestErr},
		{name: "short request", message: request[:3], decode: decodeRequestErr},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, test.decode(test.message), ErrMalformedMessage)
		})
	}
}

// TestChecksum covers the 2's complement rule: data plus checksum sums to 0.
func TestChecksum(t *testing.T) {
	t.Parallel()

	assert.Equal(t, uint8(0xC8), Checksum([]byte{0x20, 0x18}))
	assert.Equal(t, uint8(0x00), Checksum(nil))

	data := []byte{0xFF, 0x01, 0x80}

	var sum uint8
	for _, b := range append(data, Checksum(data)) {
		sum += b
	}

	assert.Equal(t, uint8(0), sum)
}

// decodeResponseErr returns only the error of [DecodeResponse].
//
// Parameters:
//   - message: the bytes to decode.
//
// Returns:
//   - error: the decode error.
func decodeResponseErr(message []byte) error {
	_, _, err := DecodeResponse(message)

	return err
}

// decodeRequestErr returns only the error of [DecodeRequest].
//
// Parameters:
//   - message: the bytes to decode.
//
// Returns:
//   - error: the decode error.
func decodeRequestErr(message []byte) error {
	_, _, err := DecodeRequest(message)

	return err
}
