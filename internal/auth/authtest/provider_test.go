// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authtest

import (
	"net/http"
	"strings"
	"testing"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

// TestProvider covers the provider as a relying party sees it. Discovery works
// and signed tokens verify. A code is exchanged only with its PKCE verifier.
// It is exchanged only once.
func TestProvider(t *testing.T) {
	t.Parallel()

	provider := New(t)

	discovered, err := oidc.NewProvider(t.Context(), provider.Issuer())
	require.NoError(t, err)

	verifier := discovered.Verifier(&oidc.Config{ClientID: "client"}) //nolint:exhaustruct // Every check stays on.

	token, err := verifier.Verify(t.Context(), provider.Sign(t, map[string]any{"sub": "user", "aud": "client"}))
	require.NoError(t, err)
	assert.Equal(t, "user", token.Subject)

	config := &oauth2.Config{ //nolint:exhaustruct // A public client.
		ClientID: "client", Endpoint: discovered.Endpoint(), RedirectURL: "https://gpsu.example/callback",
	}
	codeVerifier := oauth2.GenerateVerifier()
	authURL := config.AuthCodeURL("state", oidc.Nonce("nonce"), oauth2.S256ChallengeOption(codeVerifier))

	state, code := provider.Authorize(t, authURL, map[string]any{"sub": "user", "aud": "client"})
	assert.Equal(t, "state", state)

	_, err = config.Exchange(t.Context(), code, oauth2.VerifierOption("wrong"))
	require.Error(t, err, "the wrong verifier is refused, and the code is spent")

	_, code = provider.Authorize(t, authURL, map[string]any{"sub": "user", "aud": "client"})

	exchanged, err := config.Exchange(t.Context(), code, oauth2.VerifierOption(codeVerifier))
	require.NoError(t, err)

	idToken, err := verifier.Verify(t.Context(), exchanged.Extra("id_token").(string)) //nolint:forcetypeassert // Checked by Verify.
	require.NoError(t, err)
	assert.Equal(t, "nonce", idToken.Nonce)
}

// TestProviderDownAndBadRequest covers discovery while the provider is down.
// It also covers a token request that is not a form.
func TestProviderDownAndBadRequest(t *testing.T) {
	t.Parallel()

	provider := New(t)
	provider.SetDown(true)

	_, err := oidc.NewProvider(t.Context(), provider.Issuer())
	require.Error(t, err)

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, provider.Issuer()+"/token",
		strings.NewReader("%zz"))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	assert.Equal(t, http.StatusBadRequest, response.StatusCode)
}
