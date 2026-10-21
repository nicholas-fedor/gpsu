// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rmcpplus

import (
	"crypto/rand"
	"errors"
	"testing"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// fuzzKeys are the session keys every fuzz target decodes with.
var fuzzKeys = NewSessionKeys(Suite17, []byte("fuzz session integrity key"))

// FuzzDecode covers RMCP+ packets from the network.
//
// The seed corpus is an unauthenticated setup packet, an authenticated and
// encrypted IPMI packet, and a v1.5 packet. Invariants: decoding never panics,
// every failure wraps one of the package's packet errors, and a decoded packet
// re-encodes and decodes to the same packet.
func FuzzDecode(f *testing.F) {
	for _, packet := range []Packet{
		{Payload: []byte{1, 2, 3}, SessionID: 0, Sequence: 0, PayloadType: PayloadOpenSessionRequest, Encrypted: false, Authenticated: false},
		{Payload: []byte{0x20, 0x18}, SessionID: 5, Sequence: 9, PayloadType: PayloadIPMI, Encrypted: true, Authenticated: true},
	} {
		wire, err := Encode(packet, fuzzKeys, rand.Reader)
		if err != nil {
			f.Fatal(err)
		}

		f.Add(wire)
	}

	v15, err := EncodeV15([]byte{0x20})
	if err != nil {
		f.Fatal(err)
	}

	f.Add(v15)

	f.Fuzz(func(t *testing.T, wire []byte) {
		packet, err := Decode(wire, fuzzKeys)
		if err != nil {
			if !errors.Is(err, ErrMalformedPacket) && !errors.Is(err, ErrIntegrity) {
				t.Fatalf("unexpected error kind: %v", err)
			}

			return
		}

		again, err := Encode(packet, fuzzKeys, rand.Reader)
		if err != nil {
			t.Fatalf("re-encode: %v", err)
		}

		roundTrip, err := Decode(again, fuzzKeys)
		if err != nil {
			t.Fatalf("decode re-encoded packet: %v", err)
		}

		if string(roundTrip.Payload) != string(packet.Payload) || roundTrip.Sequence != packet.Sequence {
			t.Fatalf("round trip changed the packet: %+v != %+v", roundTrip, packet)
		}
	})
}

// FuzzSetupMessages covers the session setup parsers a fake BMC and the
// client run on untrusted payloads.
//
// The seed corpus is one valid message of each kind. Invariants: no parser
// panics, and every failure wraps [ErrMalformedPacket].
func FuzzSetupMessages(f *testing.F) {
	f.Add(OpenSessionRequest{
		Algorithms: Suite17.Algorithms, ConsoleSessionID: 1, Tag: 1, MaxPrivilege: ipmi.PrivilegeAdministrator,
	}.Marshal())
	f.Add(OpenSessionResponse{
		Algorithms: Suite3.Algorithms, ConsoleSessionID: 1, BMCSessionID: 2, Tag: 1, Status: StatusOK,
		MaxPrivilege: ipmi.PrivilegeAdministrator,
	}.Marshal())
	f.Add(RAKP2{
		AuthCode: []byte{1}, BMCRandom: [RandomLength]byte{}, BMCGUID: [GUIDLength]byte{},
		ConsoleSessionID: 1, Tag: 1, Status: StatusOK,
	}.Marshal())

	parsers := []func([]byte) error{
		func(b []byte) error { _, err := UnmarshalOpenSessionRequest(b); return err },
		func(b []byte) error { _, err := UnmarshalOpenSessionResponse(b); return err },
		func(b []byte) error { _, err := UnmarshalRAKP1(b); return err },
		func(b []byte) error { _, err := UnmarshalRAKP2(b); return err },
		func(b []byte) error { _, err := UnmarshalRAKP3(b); return err },
		func(b []byte) error { _, err := UnmarshalRAKP4(b); return err },
	}

	f.Fuzz(func(t *testing.T, payload []byte) {
		for _, parse := range parsers {
			if err := parse(payload); err != nil && !errors.Is(err, ErrMalformedPacket) {
				t.Fatalf("unexpected error kind: %v", err)
			}
		}
	})
}
