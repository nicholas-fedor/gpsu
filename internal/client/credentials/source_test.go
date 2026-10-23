// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package credentials

import (
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth/authtest"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// claims are the claims of the tokens a refresh gets.
var claims = map[string]any{"sub": "nick", "aud": "gpsu-cli"}

// TestSourceFresh covers a token far from its expiry. It is used as it is.
// No refresh happens.
func TestSourceFresh(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		signIn := sample()
		signIn.Expiry = time.Now().Add(time.Hour)

		source := NewSource(NewStore(filepath.Join(t.TempDir(), "credentials.json")), &signIn, nil)

		token, err := source.Token(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "access", token.Reveal())
	})
}

// TestSourceRefreshes covers a token near its expiry. It is refreshed and
// the refresh is saved. The provider rotates refresh tokens. A second
// refresh an hour later reads the saved file. It needs the saved refresh
// token.
func TestSourceRefreshes(t *testing.T) {
	t.Parallel()

	provider := authtest.New(t)

	synctest.Test(t, func(t *testing.T) {
		store := NewStore(filepath.Join(t.TempDir(), "credentials.json"))
		signIn := sample()
		signIn.Expiry, signIn.TokenURL = time.Now().Add(10*time.Second), provider.Issuer()+"/token"
		signIn.RefreshToken = secret.Secret(provider.RefreshToken(claims))

		first, err := NewSource(store, &signIn, provider.Client()).Token(t.Context())
		require.NoError(t, err)
		assert.NotEqual(t, "access", first.Reveal())

		saved, err := store.Load()
		require.NoError(t, err)
		assert.Equal(t, first, saved.AccessToken)
		assert.NotEqual(t, signIn.RefreshToken, saved.RefreshToken, "the rotated refresh token is saved")
		assert.True(t, saved.Expiry.After(time.Now().Add(time.Minute)))

		time.Sleep(2 * time.Hour)

		second, err := NewSource(store, &saved, provider.Client()).Token(t.Context())
		require.NoError(t, err)
		assert.NotEqual(t, first, second)
	})
}

// TestSourceExpired covers a sign-in that cannot be refreshed. One has no
// refresh token. Another's refresh token is refused. Both ask to sign in
// again.
func TestSourceExpired(t *testing.T) {
	t.Parallel()

	provider := authtest.New(t)

	synctest.Test(t, func(t *testing.T) {
		store := NewStore(filepath.Join(t.TempDir(), "credentials.json"))

		bare := sample()
		bare.Expiry, bare.RefreshToken = time.Now(), ""

		_, err := NewSource(store, &bare, provider.Client()).Token(t.Context())
		require.ErrorIs(t, err, ErrExpired)

		refused := sample()
		refused.Expiry, refused.TokenURL = time.Now(), provider.Issuer()+"/token"

		_, err = NewSource(store, &refused, provider.Client()).Token(t.Context())
		require.ErrorIs(t, err, ErrExpired)
	})
}

// TestSourceUnreachable covers a provider that does not answer. The refresh
// fails. The sign-in may still work later.
func TestSourceUnreachable(t *testing.T) {
	t.Parallel()

	gone := sample()
	gone.Expiry, gone.TokenURL = time.Now(), "http://127.0.0.1:1/token"

	_, err := NewSource(NewStore(filepath.Join(t.TempDir(), "credentials.json")), &gone, nil).Token(t.Context())
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrExpired)
}
