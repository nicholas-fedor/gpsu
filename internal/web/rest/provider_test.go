// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/provider"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/rest/mocks"
)

// providerHarness returns the API with an identity provider for a caller of
// a role.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *harness: the harness.
//   - *mocks.MockProvider: the provider.
func providerHarness(t *testing.T, role auth.Role) (*harness, *mocks.MockProvider) {
	t.Helper()

	h := newHarness(t, role)
	providers := mocks.NewMockProvider(t)
	h.app = fiber.New()

	v1 := h.app.Group(Prefix, func(c fiber.Ctx) error {
		authz.SetCaller(c, &h.caller)

		return c.Next()
	})

	New(&Deps{
		Access: h.access, Charts: h.charts, Dashboards: h.boards, History: h.history, Overrides: h.overrides,
		Defaults: h.defaults, Curves: h.curves, Users: h.users, Log: h.log, Live: h.hub, Provider: providers,
	}).Register(v1)

	return h, providers
}

// TestProviderRoutes covers managing the identity provider. An admin reads,
// sets, and removes it. A personal API token may do so. The secret is never
// shown. Each refusal says why. Other roles are refused.
func TestProviderRoutes(t *testing.T) {
	t.Parallel()

	h, providers := providerHarness(t, auth.RoleAdmin)
	h.caller.Via = users.ViaToken

	set := provider.Settings{
		Name: "Authentik", Issuer: "https://auth.example/", ClientID: "gpsu-web",
		RedirectURL: "https://gpsu.example/auth/callback", Enabled: true,
	}

	providers.EXPECT().Current(mock.Anything).Return(set, nil).Times(2)
	providers.EXPECT().Save(mock.Anything, "admin", &provider.Change{
		Secret: "s3cret", Issuer: "https://auth.example/", ClientID: "gpsu-web",
	}).Return(nil).Once()

	code, body := h.do(t, http.MethodGet, "/api/v1/provider", "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"name":"Authentik","issuer":"https://auth.example/","clientID":"gpsu-web",
		"clientSecret":"encrypted","redirectURL":"https://gpsu.example/auth/callback","cli":[],"roles":{},
		"enabled":true}`, body)

	code, body = h.do(t, http.MethodPut, "/api/v1/provider",
		`{"issuer":"https://auth.example/","clientID":"gpsu-web","clientSecret":"s3cret"}`)
	assert.Equal(t, http.StatusOK, code)
	assert.NotContains(t, body, "s3cret")

	for err, want := range map[error]int{
		refusal.Newf(provider.ErrInvalid, "enter the client ID"): http.StatusBadRequest,
		provider.ErrConfirm: http.StatusConflict,
		provider.ErrCheck:   http.StatusUnprocessableEntity,
		errBroken:           http.StatusInternalServerError,
	} {
		providers.EXPECT().Save(mock.Anything, "admin", mock.Anything).Return(err).Once()

		code, body = h.do(t, http.MethodPut, "/api/v1/provider", `{"issuer":"x"}`)
		assert.Equal(t, want, code, err.Error())

		if want == http.StatusBadRequest {
			assert.Contains(t, body, "enter the client ID")
			assert.NotContains(t, body, "provider:")
		}
	}

	code, _ = h.do(t, http.MethodPut, "/api/v1/provider", `{"unknown":1}`)
	assert.Equal(t, http.StatusBadRequest, code)

	providers.EXPECT().Remove(mock.Anything, "admin").Return(nil).Once()
	providers.EXPECT().Remove(mock.Anything, "admin").Return(provider.ErrNotSet).Once()
	providers.EXPECT().Current(mock.Anything).Return(provider.Settings{}, nil).Once()

	code, _ = h.do(t, http.MethodDelete, "/api/v1/provider", "")
	assert.Equal(t, http.StatusOK, code)

	code, _ = h.do(t, http.MethodDelete, "/api/v1/provider", "")
	assert.Equal(t, http.StatusNotFound, code)

	operator, _ := providerHarness(t, auth.RoleOperator)
	code, _ = operator.do(t, http.MethodGet, "/api/v1/provider", "")
	assert.Equal(t, http.StatusForbidden, code)
}

// TestProviderSettingsOf covers how the API shows a provider. A secret in
// Vault is named. Without a provider, the secret's place is empty.
func TestProviderSettingsOf(t *testing.T) {
	t.Parallel()

	vault := &config.VaultSecret{Mount: "", Path: "gpsu/oidc", Key: "secret"}

	assert.Equal(t, SecretVault, providerSettingsOf(&provider.Settings{Enabled: true, SecretVault: vault}).ClientSecret)
	assert.Empty(t, providerSettingsOf(&provider.Settings{}).ClientSecret)
}
