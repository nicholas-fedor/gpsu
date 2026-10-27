// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package password

import (
	"errors"
	"testing"
)

// FuzzParse covers parsing stored hashes. The seeds are a reference hash, one
// with parameters out of bounds, and a truncated one. Parse never panics. It
// fails only with [ErrMalformed] or [ErrParameters]. A hash it accepts
// encodes to a string that parses to the same hash.
func FuzzParse(f *testing.F) {
	f.Add(referenceHash)
	f.Add("$argon2id$v=19$m=4096,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$QKHrg5tayLGcN+Y0HVPNaBqykOVLUxlMkZycXE1uWRM")
	f.Add("$argon2id$v=19$m=19456,t=2,p=1$c2Fsd")

	f.Fuzz(func(t *testing.T, encoded string) {
		hash, err := Parse(encoded)
		if err != nil {
			if !errors.Is(err, ErrMalformed) && !errors.Is(err, ErrParameters) {
				t.Fatalf("Parse(%q) = %v, want ErrMalformed or ErrParameters", encoded, err)
			}

			return
		}

		again, err := Parse(hash.String())
		if err != nil || again.String() != hash.String() {
			t.Fatalf("Parse(%q).String() = %q does not round trip: %v", encoded, hash.String(), err)
		}
	})
}
