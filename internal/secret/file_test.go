// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package secret

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFileResolve covers reading a secret file at each use. A trailing line
// break is dropped. A changed file gives the new secret. An empty or
// unreadable file is an error.
func TestFileResolve(t *testing.T) {
	t.Parallel()

	contents := "calvin\r\n"
	errUnreadable := errors.New("permission denied")

	file := File{
		Read: func(name string) ([]byte, error) {
			assert.Equal(t, "/run/secrets/password", name)

			if contents == "unreadable" {
				return nil, errUnreadable
			}

			return []byte(contents), nil
		},
		Path: "/run/secrets/password",
	}

	value, err := file.Resolve(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Secret("calvin"), value)

	contents = "rotated\n"

	value, err = file.Resolve(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Secret("rotated"), value)

	contents = "\n"

	_, err = file.Resolve(t.Context())
	require.ErrorIs(t, err, ErrEmpty)

	contents = "unreadable"

	_, err = file.Resolve(t.Context())
	require.ErrorIs(t, err, errUnreadable)
	assert.Contains(t, err.Error(), "/run/secrets/password")
}
