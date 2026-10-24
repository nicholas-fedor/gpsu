// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// localHash is a hash of "correct horse battery staple" from the reference
// argon2 command.
const localHash = "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$QKHrg5tayLGcN+Y0HVPNaBqykOVLUxlMkZycXE1uWRM"

// TestLocalAccounts covers building sign-in to local accounts. It is on even
// without the configuration file's accounts. A hash that does not parse stops
// gpsu. One example is a plain password put in Vault by mistake.
func TestLocalAccounts(t *testing.T) {
	t.Parallel()

	none, err := localAccounts(nil, nil, nil, nil)
	require.NoError(t, err)
	assert.NotNil(t, none, "local sign-in is always on")

	local, err := localAccounts(&config.Local{Users: []config.LocalUser{
		{HashRef: nil, Username: "admin", Role: auth.RoleAdmin, Hash: localHash},
	}}, nil, nil, nil)
	require.NoError(t, err)
	require.NotNil(t, local)
	assert.True(t, local.Known(t.Context(), "admin"))
	assert.NotNil(t, signInOf(local))
	assert.NotNil(t, accountsOf(local))
	assert.Nil(t, signInOf(nil), "no local accounts is a nil interface")
	assert.Nil(t, accountsOf(nil))

	_, err = localAccounts(&config.Local{Users: []config.LocalUser{
		{HashRef: nil, Username: "admin", Role: auth.RoleAdmin, Hash: "calvin"},
	}}, nil, nil, nil)
	require.ErrorIs(t, err, password.ErrMalformed)
	assert.Contains(t, err.Error(), "admin")
}

// TestAuthenticator covers the identity provider's sign-in. It is absent
// without a provider. The Status page then names no issuer.
func TestAuthenticator(t *testing.T) {
	t.Parallel()

	assert.Nil(t, authenticator(nil))
	assert.Empty(t, issuerOf(&config.API{
		PublicURL: nil, ClientSecretRef: nil, Listen: "", Auth: nil, Local: nil, ProviderName: "", TrustedProxies: nil,
	}))

	cfg := &auth.Config{
		Web: auth.Client{Issuer: "https://auth.example/", ID: "web", Secret: ""}, RedirectURL: "", CLI: nil,
		Roles: auth.Roles{Admins: nil, Operators: nil, Viewers: nil},
	}
	assert.NotNil(t, authenticator(cfg))
	assert.Equal(t, "https://auth.example/", issuerOf(&config.API{
		PublicURL: nil, ClientSecretRef: nil, Listen: "", Auth: cfg, Local: nil, ProviderName: "", TrustedProxies: nil,
	}))
}

// TestServeLocalAPI covers an API with local accounts and no identity
// provider. Its sign-in page offers the password form.
func TestServeLocalAPI(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	public, err := url.Parse("http://gpsu.example")
	require.NoError(t, err)

	cfg.API = &config.API{
		PublicURL: public, Listen: "127.0.0.1:0", TrustedProxies: nil, ClientSecretRef: nil, Auth: nil,
		ProviderName: "",
		Local: &config.Local{Users: []config.LocalUser{
			{HashRef: nil, Username: "admin", Role: auth.RoleAdmin, Hash: localHash},
		}},
	}

	ctx, cancel := context.WithCancel(t.Context())
	result := fix.start(ctx, cfg)
	apiAddress := <-fix.address
	<-fix.address

	require.Eventually(t, func() bool {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
			"http://"+apiAddress+"/auth/login", http.NoBody)
		if err != nil {
			return false
		}

		request.Host = "gpsu.example"

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			return false
		}

		defer response.Body.Close()

		body, err := io.ReadAll(response.Body)

		return err == nil && response.StatusCode == http.StatusOK && strings.Contains(string(body), `name="password"`)
	}, 5*time.Second, 10*time.Millisecond)

	cancel()
	require.NoError(t, <-result)
}
