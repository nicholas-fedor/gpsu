// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package vault

import (
	"testing"
)

// FuzzDecode covers the responses the client reads from Vault: a login, a
// KV version 2 read, and an error body.
//
// The seed corpus holds one of each as Vault and OpenBao send them. It also
// holds an empty object and a login without a token. It holds a key whose
// value is a number and some garbled JSON. Decoding must never panic. A
// login that decodes has a token and no negative lease. An error message
// stays within its bound.
func FuzzDecode(f *testing.F) {
	for _, seed := range []string{
		`{"auth":{"client_token":"hvs.x","lease_duration":2764800,"renewable":true}}`,
		`{"data":{"data":{"password":"calvin"},"metadata":{"version":7,"destroyed":false}}}`,
		`{"errors":["permission denied"]}`,
		`{}`,
		`{"auth":{"lease_duration":-5}}`,
		`{"data":{"data":{"password":623}}}`,
		`{"data":`,
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, body []byte) {
		issued, err := decodeLogin(body)
		if err == nil && (issued.value == "" || issued.lease < 0) {
			t.Fatalf("decoded a login without a token or with a negative lease: %+v", issued)
		}

		_, _, _ = decodeKV(body, "password")

		if message := decodeErrors(body); len(message) > maxErrorLength+len("...") {
			t.Fatalf("error message of %d bytes is past its bound", len(message))
		}
	})
}
