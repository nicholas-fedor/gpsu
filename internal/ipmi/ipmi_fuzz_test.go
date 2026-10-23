// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ipmi

import (
	"errors"
	"testing"
)

// FuzzDecodeResponse covers response messages from the network.
//
// The seed corpus is a valid Get Device ID response, a failing completion
// code, and an empty message. Decoding must never panic. Every failure must
// wrap [ErrMalformedMessage]. A decoded response must re-encode to the same
// bytes.
func FuzzDecodeResponse(f *testing.F) {
	f.Add(EncodeResponse(
		Header{NetFn: NetFnApp, Command: CmdGetDeviceID, Sequence: 1},
		Response{Data: []byte{0x20, 0x81, 0x02, 0x86}, Code: CompletionOK},
	))
	f.Add(EncodeResponse(
		Header{NetFn: NetFnOEM, Command: 0x30, Sequence: 63},
		Response{Data: nil, Code: CompletionInvalidCommand},
	))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, message []byte) {
		header, resp, err := DecodeResponse(message)
		if err != nil {
			if !errors.Is(err, ErrMalformedMessage) {
				t.Fatalf("error does not wrap ErrMalformedMessage: %v", err)
			}

			return
		}

		request := Header{NetFn: header.NetFn &^ responseBit, Command: header.Command, Sequence: header.Sequence}
		if string(EncodeResponse(request, resp)) != string(normalizeAddresses(message)) {
			t.Fatalf("round trip changed the message: % X", message)
		}
	})
}

// FuzzDecodeRequest covers request messages the fake BMC reads.
//
// The seed corpus is a Get Device ID request and a Dell fan command. Decoding
// must never panic. Every failure must wrap [ErrMalformedMessage]. A decoded
// request must re-encode to the same bytes.
func FuzzDecodeRequest(f *testing.F) {
	f.Add(EncodeRequest(Request{Data: nil, NetFn: NetFnApp, Command: CmdGetDeviceID}, 1))
	f.Add(EncodeRequest(Request{Data: []byte{0x02, 0xFF, 0x0A}, NetFn: NetFnOEM, Command: 0x30}, 2))

	f.Fuzz(func(t *testing.T, message []byte) {
		header, req, err := DecodeRequest(message)
		if err != nil {
			if !errors.Is(err, ErrMalformedMessage) {
				t.Fatalf("error does not wrap ErrMalformedMessage: %v", err)
			}

			return
		}

		if string(EncodeRequest(req, header.Sequence)) != string(normalizeRequest(message)) {
			t.Fatalf("round trip changed the message: % X", message)
		}
	})
}

// normalizeAddresses rewrites a valid response's addresses and LUNs to the
// values [EncodeResponse] writes. Fuzzed messages then compare on content.
//
// Parameters:
//   - message: a response that decoded without error.
//
// Returns:
//   - []byte: the message with gpsu's addresses, zero LUNs, and fresh
//     checksums.
func normalizeAddresses(message []byte) []byte {
	return renormalize(message, ConsoleAddress, BMCAddress)
}

// normalizeRequest rewrites a valid request's addresses and LUNs to the values
// [EncodeRequest] writes.
//
// Parameters:
//   - message: a request that decoded without error.
//
// Returns:
//   - []byte: the message with gpsu's addresses, zero LUNs, and fresh
//     checksums.
func normalizeRequest(message []byte) []byte {
	return renormalize(message, BMCAddress, ConsoleAddress)
}

// renormalize copies message and sets its address bytes. It clears the LUN
// bits and recomputes both checksums.
//
// Parameters:
//   - message: a message that decoded without error.
//   - target: the first address byte.
//   - source: the second address byte.
//
// Returns:
//   - []byte: the normalized copy.
func renormalize(message []byte, target, source uint8) []byte {
	out := append([]byte(nil), message...)
	out[offsetTarget] = target
	out[offsetNetFn] &^= 0x03
	out[offsetHeaderChecksum] = Checksum(out[offsetTarget:offsetHeaderChecksum])
	out[offsetSource] = source
	out[offsetSequence] &^= 0x03
	out[len(out)-1] = Checksum(out[offsetSource : len(out)-1])

	return out
}
