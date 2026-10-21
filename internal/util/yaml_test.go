// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sample is a small decode target.
type sample struct {
	// Name is a string field.
	Name string `yaml:"name"`

	// Count is a number field.
	Count int `yaml:"count"`
}

// TestDecodeYAML covers a valid document and every strictness rule.
func TestDecodeYAML(t *testing.T) {
	t.Parallel()

	var got sample

	require.NoError(t, DecodeYAML([]byte("name: fan\ncount: 6\n"), &got))
	assert.Equal(t, sample{Name: "fan", Count: 6}, got)

	for name, text := range map[string]string{
		"unknown field":  "name: fan\nspeed: 30\n",
		"duplicate key":  "name: fan\nname: pump\n",
		"wrong type":     "count: many\n",
		"two documents":  "name: fan\n---\nname: pump\n",
		"empty":          "",
		"not UTF-8":      "name: \xff\n",
		"broken mapping": "name: [fan\n",
	} {
		var target sample

		require.ErrorIs(t, DecodeYAML([]byte(text), &target), ErrYAML, name)
	}
}
