// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 uses HMAC-SHA-1, the only hash every authenticator app supports.
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// TOTP parameters.
const (
	// Digits is how many digits a code has.
	Digits = 6

	// Step is how long a code lasts.
	Step = 30 * time.Second

	// secretBytes is how long a secret is. RFC 4226 §4 asks for at least 128
	// bits and recommends 160.
	secretBytes = 20

	// modulus keeps the last six digits of a truncated HMAC.
	modulus = 1_000_000

	// skew is how many steps either side of now a code may come from.
	skew = 1

	// offsetMask takes the low four bits of the HMAC's last byte. They pick
	// where the code is read from (RFC 4226 §5.4).
	offsetMask = 0x0f

	// signMask clears the top bit of the four bytes read. The code is then
	// the same as an unsigned or a signed reading (RFC 4226 §5.4).
	signMask = 0x7fffffff
)

// encoding writes a secret as authenticator apps read it: base32 without
// padding.
var encoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret makes a random secret.
//
// Returns:
//   - secret.Secret: the secret in base32.
func NewSecret() secret.Secret {
	var raw [secretBytes]byte

	_, _ = rand.Read(raw[:])

	return secret.Secret(encoding.EncodeToString(raw[:]))
}

// Code returns the code of a step.
//
// Parameters:
//   - key: the secret in base32.
//   - step: the step's number from the Unix epoch.
//
// Returns:
//   - string: the code with its leading zeros.
//   - error: a secret that is not base32.
func Code(key secret.Secret, step uint64) (string, error) {
	raw, err := encoding.DecodeString(strings.ToUpper(key.Reveal()))
	if err != nil {
		return "", fmt.Errorf("totp: read the secret: %w", err)
	}

	return hotp(raw, step), nil
}

// StepOf returns the step a time falls in.
//
// Parameters:
//   - at: the time.
//
// Returns:
//   - uint64: the step's number from the Unix epoch.
func StepOf(at time.Time) uint64 {
	return uint64(at.Unix()) / uint64(Step/time.Second) //nolint:gosec // gpsu's clock is after the Unix epoch.
}

// URI returns the key URI an authenticator app reads from a QR code.
//
// Parameters:
//   - key: the secret in base32.
//   - issuer: names the service in the app, such as "gpsu".
//   - account: names the account in the app.
//
// Returns:
//   - string: the otpauth URI. It holds the secret.
func URI(key secret.Secret, issuer, account string) string {
	query := url.Values{
		"secret": {key.Reveal()}, "issuer": {issuer}, "algorithm": {"SHA1"},
		"digits": {strconv.Itoa(Digits)}, "period": {strconv.Itoa(int(Step / time.Second))},
	}

	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)

	return "otpauth://totp/" + label + "?" + query.Encode()
}

// Verify checks a code typed at a time. It accepts the step the time falls in
// and the step on either side. It refuses a step at or before the last one
// used.
//
// Parameters:
//   - key: the secret in base32.
//   - typed: the code as typed. Spaces are ignored.
//   - at: when it was typed.
//   - lastUsed: the last step used, or 0 for none.
//
// Returns:
//   - uint64: the step the code matched.
//   - bool: true when the code matched an unused step.
//   - error: a secret that is not base32.
func Verify(key secret.Secret, typed string, at time.Time, lastUsed uint64) (uint64, bool, error) {
	raw, err := encoding.DecodeString(strings.ToUpper(key.Reveal()))
	if err != nil {
		return 0, false, fmt.Errorf("totp: read the secret: %w", err)
	}

	typed = strings.ReplaceAll(typed, " ", "")

	now := StepOf(at)

	for offset := -skew; offset <= skew; offset++ {
		step := now + uint64(offset)
		if step <= lastUsed {
			continue
		}

		if subtle.ConstantTimeCompare([]byte(hotp(raw, step)), []byte(typed)) == 1 {
			return step, true, nil
		}
	}

	return 0, false, nil
}

// hotp returns a step's code from the raw secret. It follows RFC 4226 §5.3:
// dynamic truncation of the HMAC of the step's eight big-endian bytes.
//
// Parameters:
//   - raw: the secret's bytes.
//   - step: the step.
//
// Returns:
//   - string: the six digits.
func hotp(raw []byte, step uint64) string {
	mac := hmac.New(sha1.New, raw)

	_, _ = mac.Write(binary.BigEndian.AppendUint64(nil, step)) // A hash.Hash never returns an error.

	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & offsetMask
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & signMask

	return fmt.Sprintf("%0*d", Digits, value%modulus)
}
