// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth/authtest"
)

// TestProviderChanges covers an identity provider changed while gpsu runs.
// Without one, sign-in through it is not found. Its command-line clients and
// tokens are gone. Set again, it works at once. A sign-in that began with
// another provider is refused at the callback.
func TestProviderChanges(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	require.Equal(t, http.StatusSeeOther, fix.signIn(t, "/page", "viewers").StatusCode)

	fix.live.Set(nil)

	login, _ := fix.do(t, http.MethodGet, "/auth/login", nil, nil)
	assert.Equal(t, http.StatusNotFound, login.StatusCode)

	status, _ := fix.me(t, fix.bearer(t, "cli-user", "viewers"))
	assert.Equal(t, http.StatusUnauthorized, status)

	_, body := fix.do(t, http.MethodGet, "/auth/cli", nil, nil)

	var clients CLI
	require.NoError(t, json.Unmarshal([]byte(body), &clients))
	assert.Empty(t, clients.Clients)

	fix.live.Set(providerConfig(fix.provider, siteURL))
	require.Equal(t, http.StatusSeeOther, fix.signIn(t, "/page", "viewers").StatusCode)

	begun, _ := fix.do(t, http.MethodGet, "/auth/login", nil, nil)
	require.Equal(t, http.StatusSeeOther, begun.StatusCode)

	state, code := fix.provider.Authorize(t, begun.Header.Get("Location"), map[string]any{
		"sub": "web-user", "aud": webID, "name": "Nick", "groups": []string{"viewers"},
	})

	fix.live.Set(providerConfig(authtest.New(t), siteURL))

	callback, _ := fix.do(t, http.MethodGet, "/auth/callback?state="+url.QueryEscape(state)+"&code="+code, nil, nil)
	assert.Equal(t, http.StatusUnauthorized, callback.StatusCode)
}
