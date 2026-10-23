// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestStripJSONC covers JSON with comments. Comments go. Trailing commas go
// and the space after them stays.
// Slashes and escaped quotes inside strings stay. An unclosed comment or
// string ends the text.
func TestStripJSONC(t *testing.T) {
	t.Parallel()

	for input, want := range map[string]string{
		`{"a": 1, // one` + "\n" + `"b": [1, 2, ], }`:        `{"a": 1, ` + "\n" + `"b": [1, 2 ] }`,
		`{"url": "http://x//y", "q": "say \"hi\" /* no */"}`: `{"url": "http://x//y", "q": "say \"hi\" /* no */"}`,
		`{/* block */"a": /* inner */ 1}`:                    `{"a":  1}`,
		`{"a": 1 /* never closed`:                            `{"a": 1 `,
		`{"a": "never closed`:                                `{"a": "never closed`,
		`[1,` + "\n\t" + `]`:                                 "[1\n\t]",
		`// only a comment`:                                  ``,
	} {
		assert.Equal(t, want, string(stripJSONC([]byte(input))), input)
	}
}
