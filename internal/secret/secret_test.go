// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package secret

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// keyPassword is the log key the redaction test writes under.
const keyPassword = "password"

// TestSecretRedacts covers every way a Secret can be rendered, because one
// missed path is enough to leak a BMC password into a log.
func TestSecretRedacts(t *testing.T) {
	t.Parallel()

	value := Secret("calvin")

	for _, rendered := range []string{
		value.String(),
		value.GoString(),
		fmt.Sprintf("%v %s %q %+v %#v %x", value, value, value, value, value, value),
		value.LogValue().String(),
	} {
		assert.NotContains(t, rendered, "calvin")
	}

	encoded, err := json.Marshal(struct {
		Password Secret `json:"password"`
	}{Password: value})
	require.NoError(t, err)
	assert.JSONEq(t, `{"password":"[redacted]"}`, string(encoded))

	text, err := value.MarshalText()
	require.NoError(t, err)
	assert.Equal(t, redacted, string(text))

	var logged bytes.Buffer

	slog.New(slog.NewTextHandler(&logged, nil)).InfoContext(t.Context(), "Login", keyPassword, value)
	assert.NotContains(t, logged.String(), "calvin")
}

// TestSecretReveal covers the one accessor that returns the value.
func TestSecretReveal(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "calvin", Secret("calvin").Reveal())
}

// TestSecretResolve covers a secret held in memory, which resolves to itself.
func TestSecretResolve(t *testing.T) {
	t.Parallel()

	value, err := Secret("calvin").Resolve(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Secret("calvin"), value)
}
