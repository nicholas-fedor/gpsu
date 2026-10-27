// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package totp

import (
	"encoding/base32"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// rfcSecret is the SHA-1 seed of RFC 6238 Appendix B in base32.
var rfcSecret = secret.Secret(base32.StdEncoding.EncodeToString([]byte("12345678901234567890")))

// TestCode covers RFC 6238 Appendix B's SHA-1 test vectors. The RFC gives
// eight digits. The six-digit code is their last six.
func TestCode(t *testing.T) {
	t.Parallel()

	for unix, eight := range map[int64]string{
		59: "94287082", 1111111109: "07081804", 1111111111: "14050471", 1234567890: "89005924",
		2000000000: "69279037", 20000000000: "65353130",
	} {
		got, err := Code(rfcSecret, StepOf(time.Unix(unix, 0)))
		require.NoError(t, err)
		assert.Equal(t, eight[2:], got, "%+v", unix)
	}

	_, err := Code("not base32!", 1)
	require.Error(t, err)
}

// TestVerify covers checking a code. A code from now or one step either side
// matches. One two steps away does not. A step already used is refused. So
// is a step before it.
func TestVerify(t *testing.T) {
	t.Parallel()

	at := time.Unix(1111111111, 0)
	now := StepOf(at)

	for _, offset := range []int64{-1, 0, 1} {
		typed, err := Code(rfcSecret, uint64(int64(now)+offset))
		require.NoError(t, err)

		step, ok, err := Verify(rfcSecret, typed[:3]+" "+typed[3:], at, 0)
		require.NoError(t, err)
		assert.True(t, ok, "%+v", offset)
		assert.Equal(t, uint64(int64(now)+offset), step)
	}

	far, err := Code(rfcSecret, now+2)
	require.NoError(t, err)

	_, ok, err := Verify(rfcSecret, far, at, 0)
	require.NoError(t, err)
	assert.False(t, ok, "two steps away is too far")

	current, err := Code(rfcSecret, now)
	require.NoError(t, err)

	_, ok, err = Verify(rfcSecret, current, at, now)
	require.NoError(t, err)
	assert.False(t, ok, "a used step is refused")

	earlier, err := Code(rfcSecret, now-1)
	require.NoError(t, err)

	_, ok, err = Verify(rfcSecret, earlier, at, now)
	require.NoError(t, err)
	assert.False(t, ok, "a step before the last one used is refused")

	_, _, err = Verify("not base32!", current, at, 0)
	require.Error(t, err)
}

// TestNewSecretAndURI covers a new secret and its key URI. The secret is 160
// bits in base32. The URI names the account and states each parameter.
func TestNewSecretAndURI(t *testing.T) {
	t.Parallel()

	key := NewSecret()
	assert.Len(t, key.Reveal(), 32)
	assert.NotEqual(t, key, NewSecret())

	parsed, err := url.Parse(URI(key, "gpsu", "nick fedor"))
	require.NoError(t, err)
	assert.Equal(t, "otpauth", parsed.Scheme)
	assert.Equal(t, "totp", parsed.Host)
	assert.Equal(t, "/gpsu:nick fedor", parsed.Path)
	assert.Equal(t, url.Values{
		"secret": {key.Reveal()}, "issuer": {"gpsu"}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"},
	}, parsed.Query())
}
