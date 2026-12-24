// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Hash is a parsed Argon2id hash.
type Hash struct {
	// salt is the random salt.
	salt []byte

	// key is the derived key.
	key []byte

	// memory is the memory cost in KiB.
	memory uint32

	// passes is the number of passes over the memory.
	passes uint32

	// lanes is the degree of parallelism.
	lanes uint8
}

// Parameters of new hashes come from RFC 9106 Section 4.
const (
	// memory is the memory cost in KiB: 64 MiB.
	memory = 64 * 1024

	// passes is the number of passes.
	passes = 3

	// lanes is the degree of parallelism.
	lanes = 4

	// saltLength is the salt's length in bytes.
	saltLength = 16

	// keyLength is the derived key's length in bytes.
	keyLength = 32
)

// Bounds a parsed hash must keep. They refuse a hash too weak to protect its
// password. They also refuse one so costly that verifying it would exhaust the
// host.
const (
	// minMemory is the least memory cost in KiB: 19 MiB.
	minMemory = 19 * 1024

	// maxMemory is the most memory cost in KiB: 1 GiB.
	maxMemory = 1024 * 1024

	// maxPasses is the most passes.
	maxPasses = 16

	// maxLanes is the most lanes.
	maxLanes = 16

	// minBytes is the shortest salt or key in bytes.
	minBytes = 16

	// maxBytes is the longest salt or key in bytes.
	maxBytes = 64
)

// Password lengths count characters after normalization.
const (
	// MinLength is the shortest password a new hash accepts. NIST SP
	// 800-63B-4 Section 3.1.1.2 asks for 15 characters when a password is
	// the only factor.
	MinLength = 15

	// MaxLength is the longest password accepted.
	MaxLength = 256
)

// version is the Argon2 version a hash must name: 0x13.
const version = argon2.Version

// prefix starts every hash.
const prefix = "$argon2id$"

// Errors.
var (
	// ErrMalformed reports a hash that is not an Argon2id PHC string.
	ErrMalformed = errors.New("password: not an argon2id hash")

	// ErrParameters reports a hash whose parameters are out of bounds.
	ErrParameters = errors.New("password: argon2id parameters out of bounds")

	// ErrTooShort reports a password shorter than [MinLength].
	ErrTooShort = fmt.Errorf("password: shorter than %d characters", MinLength)

	// ErrTooLong reports a password longer than [MaxLength].
	ErrTooLong = fmt.Errorf("password: longer than %d characters", MaxLength)
)

// encoding encodes the salt and key: standard base64 without padding.
var encoding = base64.RawStdEncoding

// New hashes a password with a random salt.
//
// Parameters:
//   - password: the password of [MinLength] to [MaxLength] characters.
//
// Returns:
//   - Hash: the hash.
//   - error: [ErrTooShort] or [ErrTooLong].
func New(password secret.Secret) (Hash, error) {
	normalized, err := Check(password)
	if err != nil {
		return Hash{}, err
	}

	var salt [saltLength]byte

	_, _ = rand.Read(salt[:])

	return Hash{
		salt: salt[:], key: argon2.IDKey([]byte(normalized), salt[:], passes, memory, lanes, keyLength),
		memory: memory, passes: passes, lanes: lanes,
	}, nil
}

// Check normalizes a new password and checks its length.
//
// Parameters:
//   - password: the password.
//
// Returns:
//   - string: the password in NFKC.
//   - error: [ErrTooShort] or [ErrTooLong].
func Check(password secret.Secret) (string, error) {
	normalized := norm.NFKC.String(password.Reveal())

	switch length := utf8.RuneCountInString(normalized); {
	case length < MinLength:
		return "", ErrTooShort
	case length > MaxLength:
		return "", ErrTooLong
	default:
		return normalized, nil
	}
}

// Parse reads a PHC string.
//
// Parameters:
//   - encoded: the hash. Space around it is ignored.
//
// Returns:
//   - Hash: the hash.
//   - error: [ErrMalformed], or [ErrParameters] for parameters out of
//     bounds.
func Parse(encoded string) (Hash, error) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(encoded), prefix)
	if !ok {
		return Hash{}, ErrMalformed
	}

	fields := strings.Split(rest, "$")
	if len(fields) != 4 || fields[0] != "v="+strconv.Itoa(version) {
		return Hash{}, ErrMalformed
	}

	hash, err := parseParameters(fields[1])
	if err != nil {
		return Hash{}, err
	}

	hash.salt, err = encoding.DecodeString(fields[2])
	if err != nil {
		return Hash{}, ErrMalformed
	}

	hash.key, err = encoding.DecodeString(fields[3])
	if err != nil {
		return Hash{}, ErrMalformed
	}

	if !validLength(hash.salt) || !validLength(hash.key) {
		return Hash{}, ErrParameters
	}

	return hash, nil
}

// String encodes the hash as a PHC string.
//
// Returns:
//   - string: the hash.
func (h Hash) String() string {
	return fmt.Sprintf("%sv=%d$m=%d,t=%d,p=%d$%s$%s", prefix, version, h.memory, h.passes, h.lanes,
		encoding.EncodeToString(h.salt), encoding.EncodeToString(h.key))
}

// Verify reports whether a password matches the hash. It compares in constant
// time.
//
// Parameters:
//   - password: the password.
//
// Returns:
//   - bool: true when it matches.
func (h Hash) Verify(password secret.Secret) bool {
	if len(h.key) == 0 || utf8.RuneCountInString(password.Reveal()) > MaxLength {
		return false
	}

	normalized := norm.NFKC.String(password.Reveal())
	//nolint:gosec // G115: Parse and New keep the key at most 64 bytes.
	derived := argon2.IDKey([]byte(normalized), h.salt, h.passes, h.memory, h.lanes, uint32(len(h.key)))

	return subtle.ConstantTimeCompare(derived, h.key) == 1
}

// parseParameters reads the m, t, and p parameters in that order.
//
// Parameters:
//   - field: the parameters such as "m=65536,t=3,p=4".
//
// Returns:
//   - Hash: a hash with the parameters set.
//   - error: each problem as [ErrMalformed], or as [ErrParameters] for a
//     value out of bounds.
func parseParameters(field string) (Hash, error) {
	memoryCost, rest, _ := strings.Cut(field, ",")
	passCount, laneCount, _ := strings.Cut(rest, ",")

	var hash Hash

	err := errors.Join(
		parseNumber(&hash.memory, memoryCost, "m=", minMemory, maxMemory),
		parseNumber(&hash.passes, passCount, "t=", 1, maxPasses),
		parseNumber(&hash.lanes, laneCount, "p=", 1, maxLanes),
	)
	if err != nil {
		return Hash{}, err
	}

	return hash, nil
}

// parseNumber reads one parameter into its field. The bounds have the field's
// type. A number within them therefore always fits the field.
//
// Parameters:
//   - target: the field.
//   - text: the parameter such as "m=65536".
//   - name: the parameter's name with its equals sign.
//   - low: the least allowed.
//   - high: the most allowed.
//
// Returns:
//   - error: [ErrMalformed], or [ErrParameters] for a number out of bounds.
func parseNumber[Number uint8 | uint32](target *Number, text, name string, low, high Number) error {
	raw, ok := strings.CutPrefix(text, name)
	if !ok {
		return ErrMalformed
	}

	value, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		return ErrMalformed
	}

	if value < uint64(low) || value > uint64(high) {
		return ErrParameters
	}

	*target = Number(value)

	return nil
}

// validLength reports whether a salt or a key is 16 to 64 bytes long.
//
// Parameters:
//   - value: the salt or the key.
//
// Returns:
//   - bool: true when its length is in bounds.
func validLength(value []byte) bool {
	return len(value) >= minBytes && len(value) <= maxBytes
}
