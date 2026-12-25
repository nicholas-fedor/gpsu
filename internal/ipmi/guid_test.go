// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ipmi

import (
	"bytes"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestGUID covers GUIDs in the form a Dell iDRAC sends, in the reverse byte order, and
// without the variant of a UUID. A value that identifies no system is neither the same as
// another nor different.
func TestGUID(t *testing.T) {
	t.Parallel()

	first := GUID([]byte("DELL\x59\x00\x10\x33\x80\x51\xb6\xc0\x4f\x32\x57\x32"))
	second := GUID([]byte("DELL\x32\x00\x10\x37\x80\x42\xb1\xc0\x4f\x34\x33\x4a"))

	// reversed returns a GUID with its last byte first.
	reversed := func(guid GUID) GUID {
		slices.Reverse(guid[:])

		return guid
	}

	for name, test := range map[string]struct {
		one, other GUID
		differs    bool
		same       bool
	}{
		"two systems":           {one: first, other: second, differs: true},
		"two reversed systems":  {one: reversed(first), other: reversed(second), differs: true},
		"without a variant":     {one: first, other: GUID{7: 0x01}, differs: true},
		"one without a variant": {one: GUID{7: 0x01}, other: GUID{7: 0x01}, same: true},
		"one system":            {one: first, other: first, same: true},
		"zeros":                 {one: first, other: GUID{}},
		"a run of FFh":          {one: first, other: GUID(bytes.Repeat([]byte{0xFF}, len(first)))},
		"both zeros":            {},
		"both unknown":          {one: GUID{}, other: GUID(bytes.Repeat([]byte{0xFF}, len(first)))},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, test.differs, test.one.Differs(test.other))
			assert.Equal(t, test.differs, test.other.Differs(test.one))
			assert.Equal(t, test.same, test.one.Same(test.other))
		})
	}
}

// TestGUIDOr covers merging what is known of one system's GUID. A value that identifies no
// system never replaces one that does.
func TestGUIDOr(t *testing.T) {
	t.Parallel()

	known, other := GUID{1}, GUID{2}
	filled := GUID(bytes.Repeat([]byte{0xFF}, len(known)))

	assert.Equal(t, known, known.Or(other))
	assert.Equal(t, known, known.Or(filled))
	assert.Equal(t, known, GUID{}.Or(known))
	assert.Equal(t, known, filled.Or(known))
	assert.Equal(t, GUID{}, filled.Or(GUID{}))
}
