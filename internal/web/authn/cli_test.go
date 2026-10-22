// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCLI covers how the command line signs in. Anyone may read it without
// a session or a token. It names each public client and its issuer, and it
// starts no session.
func TestCLI(t *testing.T) {
	t.Parallel()

	f := newFixture(t)

	response, body := f.do(t, http.MethodGet, "/auth/cli", nil, nil)
	require.Equal(t, http.StatusOK, response.StatusCode, body)
	assert.Empty(t, response.cookies, "no session starts")

	var cli CLI

	require.NoError(t, json.Unmarshal([]byte(body), &cli))
	assert.Equal(t, CLI{Clients: []CLIClient{{Issuer: f.provider.Issuer(), ClientID: cliID}}}, cli)
}
