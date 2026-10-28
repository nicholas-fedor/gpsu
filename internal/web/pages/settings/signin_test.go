// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/provider"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/signin"
)

// authentik is a provider as the service returns it.
var authentik = provider.Settings{
	Name: "Authentik", Issuer: "https://auth.example/", ClientID: "gpsu-web",
	RedirectURL: "https://gpsu.example/auth/callback", Enabled: true,
	CLI:   []provider.Client{{Issuer: "https://auth.example/cli/", ClientID: "gpsu-cli"}},
	Roles: provider.Roles{Admins: []string{"admins", "ops"}},
}

// TestShowSignIn covers the Sign-in page. Without a provider, it offers to
// add one. With one, it shows its settings and can confirm a removal. The
// secret is never shown.
func TestShowSignIn(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.provider.EXPECT().Current(mock.Anything).Return(provider.Settings{
		RedirectURL: "https://gpsu.example/auth/callback",
	}, nil).Once()
	h.provider.EXPECT().Current(mock.Anything).Return(authentik, nil).Times(2)

	reply := h.page.Get(t, "/settings/sign-in")
	assert.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{"Current: Disabled", "Add provider", "https://gpsu.example/auth/callback"} {
		assert.Contains(t, reply.Body, part)
	}

	assert.NotContains(t, reply.Body, "Remove provider")

	reply = h.page.Get(t, "/settings/sign-in?done=saved")
	for _, part := range []string{
		"Identity provider saved.", "Current: Enabled", `value="admins, ops"`, `value="https://auth.example/cli/"`,
		"A secret is saved.", "Save changes", "Remove provider",
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.NotContains(t, reply.Body, "Remove the identity provider?")

	reply = h.page.Get(t, "/settings/sign-in?confirm=remove")
	assert.Contains(t, reply.Body, "Remove the identity provider?")
}

// TestSaveSignIn covers saving the provider from the form. Groups split on
// commas. An empty client row is dropped. A new issuer asks to confirm and
// keeps the typed secret for it. Each refusal is explained.
func TestSaveSignIn(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	form := url.Values{
		"name": {"Authentik"}, "issuer": {"https://auth.example/"}, "clientID": {"gpsu-web"},
		"clientSecret": {"s3cret"}, "clientSecretVault": {""}, "admins": {" admins, ,ops "},
		"operators": {""}, "viewers": {"staff"}, "cliIssuer": {"https://auth.example/cli/", ""},
		"cliClientID": {"gpsu-cli", ""},
	}
	want := &provider.Change{
		Secret: "s3cret", Name: "Authentik", Issuer: "https://auth.example/", ClientID: "gpsu-web",
		CLI:   []provider.Client{{Issuer: "https://auth.example/cli/", ClientID: "gpsu-cli"}},
		Roles: provider.Roles{Admins: []string{"admins", "ops"}, Viewers: []string{"staff"}},
	}

	h.provider.EXPECT().Save(mock.Anything, "admin", want).Return(nil).Once()

	reply := h.page.Post(t, "/settings/sign-in", form)
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/sign-in?done=saved", reply.Header.Get("Location"))

	h.provider.EXPECT().Current(mock.Anything).Return(authentik, nil)

	for err, test := range map[error]struct {
		want   string
		status int
	}{
		provider.ErrConfirm: {want: "Change the issuer?", status: http.StatusOK},
		refusal.Newf(provider.ErrInvalid, "enter the client ID"): {
			want: "Nothing was saved. Enter the client ID.", status: http.StatusBadRequest,
		},
		provider.ErrCheck: {want: "The issuer didn&#39;t answer.", status: http.StatusUnprocessableEntity},
		errBroken:         {want: "", status: http.StatusInternalServerError},
	} {
		h.provider.EXPECT().Save(mock.Anything, "admin", mock.Anything).Return(err).Once()

		reply = h.page.Post(t, "/settings/sign-in", form)
		assert.Equal(t, test.status, reply.Status, err.Error())
		assert.Contains(t, reply.Body, test.want, err.Error())

		if err == provider.ErrConfirm { //nolint:errorlint // The map's keys are compared as they are.
			assert.Contains(t, reply.Body, `value="s3cret"`, "confirming sends the typed secret again")
		} else {
			assert.NotContains(t, reply.Body, "s3cret")
		}
	}

	form.Set("confirmIssuer", "on")
	form.Set("clientSecretVault", "kv:gpsu/oidc#secret")
	form.Set("clientSecret", "")

	confirmed := *want
	confirmed.Secret, confirmed.ConfirmIssuer = "", true
	confirmed.SecretVault = &config.VaultSecret{Mount: "kv", Path: "gpsu/oidc", Key: "secret"}
	h.provider.EXPECT().Save(mock.Anything, "admin", &confirmed).Return(nil).Once()

	assert.Equal(t, http.StatusSeeOther, h.page.Post(t, "/settings/sign-in", form).Status)

	form.Set("clientSecretVault", "no-key")

	reply = h.page.Post(t, "/settings/sign-in", form)
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "MOUNT:PATH#KEY")
}

// TestRemoveSignIn covers removing the provider. A provider already gone is
// not a failure.
func TestRemoveSignIn(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.provider.EXPECT().Remove(mock.Anything, "admin").Return(nil).Once()
	h.provider.EXPECT().Remove(mock.Anything, "admin").Return(provider.ErrNotSet).Once()
	h.provider.EXPECT().Remove(mock.Anything, "admin").Return(errBroken).Once()

	for range 2 {
		reply := h.page.Post(t, "/settings/sign-in/remove", url.Values{})
		assert.Equal(t, http.StatusSeeOther, reply.Status)
		assert.Equal(t, "/settings/sign-in?done=removed", reply.Header.Get("Location"))
	}

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/sign-in/remove", url.Values{}).Status)

	h.provider.EXPECT().Current(mock.Anything).Return(provider.Settings{}, nil).Once()
	assert.Contains(t, h.page.Get(t, "/settings/sign-in?done=removed").Body, "Identity provider removed.")
}

// TestSignInLimits covers the sign-in limits card. It shows what an admin set
// and names each default. Saving sends the typed limits and confirms them. A
// value that does not read or falls outside its bounds is refused. The page
// then keeps what was typed.
func TestSignInLimits(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.provider.EXPECT().Current(mock.Anything).Return(authentik, nil)

	reply := h.page.Get(t, "/settings/sign-in?done=limits")
	for _, part := range []string{
		"Sign-in limits saved.", `action="/settings/sign-in/limits"`, "Default: 12h.", "Default: 168h.", "Default: 5.",
		`name="requireSecondFactor" value="on"`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	h.limits.EXPECT().Save(mock.Anything, "admin", &signin.Limits{
		IdleTimeout: 2 * time.Hour, Failures: 3, RequireSecondFactor: true,
	}).Return(nil).Once()

	reply = h.page.Post(t, "/settings/sign-in/limits", url.Values{
		"idleTimeout": {" 2h "}, "sessionLength": {""}, "failures": {"3"}, "firstWait": {""}, "longestWait": {""},
		"requireSecondFactor": {"on"},
	})
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/sign-in?done=limits", reply.Header.Get("Location"))

	reply = h.page.Post(t, "/settings/sign-in/limits", url.Values{"firstWait": {"soon"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. Enter the first wait as a duration such as 12h.")
	assert.Contains(t, reply.Body, `value="soon"`)

	h.limits.EXPECT().Save(mock.Anything, "admin", mock.Anything).
		Return(refusal.Newf(signin.ErrInvalid, "the idle timeout must be from 5m to 720h")).Once()

	reply = h.page.Post(t, "/settings/sign-in/limits", url.Values{"idleTimeout": {"1m"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. The idle timeout must be from 5m to 720h.")

	h.limits.EXPECT().Save(mock.Anything, "admin", mock.Anything).Return(errBroken).Once()
	assert.Equal(t, http.StatusInternalServerError,
		h.page.Post(t, "/settings/sign-in/limits", url.Values{"idleTimeout": {"1h"}}).Status)
}
