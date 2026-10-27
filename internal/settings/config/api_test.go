// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAPIRejects covers each invalid public URL and proxy. gpsu needs a
// public URL.
func TestAPIRejects(t *testing.T) {
	t.Parallel()

	for name, env := range map[string]map[string]string{
		"no public URL":               {},
		"relative public URL":         {"GPSU_PUBLIC_URL": "gpsu.example"},
		"public URL with a path":      {"GPSU_PUBLIC_URL": "https://gpsu.example/fans"},
		"public URL with credentials": {"GPSU_PUBLIC_URL": "https://u:p@gpsu.example"},
		"ftp public URL":              {"GPSU_PUBLIC_URL": "ftp://gpsu.example"},
		"bad proxy":                   {"GPSU_PUBLIC_URL": publicURL, "GPSU_TRUSTED_PROXIES": "gateway"},
	} {
		_, err := resolve(env, nil)
		require.ErrorIs(t, err, ErrInvalidSetting, name)
	}
}
