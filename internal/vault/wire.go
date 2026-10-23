// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package vault

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// loginResponse is the part of a login response gpsu reads.
type loginResponse struct {
	// Auth holds the token.
	Auth *loginAuth `json:"auth"`
}

// loginAuth is a login response's token.
type loginAuth struct {
	// ClientToken is the Vault token.
	ClientToken string `json:"client_token"` //nolint:tagliatelle // Vault's wire format.

	// LeaseDuration is the token's lifetime in seconds.
	LeaseDuration int64 `json:"lease_duration"` //nolint:tagliatelle // Vault's wire format.
}

// kvResponse is the part of a KV version 2 read gpsu reads.
type kvResponse struct {
	// Data holds the secret and its metadata.
	Data *kvData `json:"data"`
}

// kvData is a KV version 2 secret and its metadata.
type kvData struct {
	// Data are the secret's keys and values.
	Data map[string]any `json:"data"`

	// Metadata describes the version read.
	Metadata kvMetadata `json:"metadata"`
}

// kvMetadata describes the version of a secret read.
type kvMetadata struct {
	// Version is the version read.
	Version int `json:"version"`
}

// errorResponse is the body Vault sends with an error status.
type errorResponse struct {
	// Errors are the error messages.
	Errors []string `json:"errors"`
}

// token is a Vault token and how long it lasts.
type token struct {
	// value is the token.
	value secret.Secret

	// lease is how long it lasts, or zero for no limit.
	lease time.Duration
}

// maxErrorLength bounds an error message from Vault in gpsu's own errors.
const maxErrorLength = 200

// Decoding errors.
var (
	// errNoToken reports a login response without a token.
	errNoToken = errors.New("login response has no token")

	// errNoData reports a read response without a secret.
	errNoData = errors.New("response has no secret data")

	// errNoKey reports a secret without the key asked for.
	errNoKey = errors.New("secret has no such key")

	// errNotString reports a key whose value is not a string.
	errNotString = errors.New("secret value is not a string")
)

// decodeLogin reads the token from a login response.
//
// Parameters:
//   - body: the response body.
//
// Returns:
//   - token: the token.
//   - error: a body that does not decode or holds no token.
func decodeLogin(body []byte) (token, error) {
	var response loginResponse

	err := json.Unmarshal(body, &response)
	if err != nil {
		return token{}, fmt.Errorf("decode login response: %w", err)
	}

	if response.Auth == nil || response.Auth.ClientToken == "" {
		return token{}, errNoToken
	}

	lease := max(response.Auth.LeaseDuration, 0)

	return token{value: secret.Secret(response.Auth.ClientToken), lease: time.Duration(lease) * time.Second}, nil
}

// decodeKV reads one key from a KV version 2 read.
//
// Parameters:
//   - body: the response body.
//   - key: the key.
//
// Returns:
//   - secret.Secret: the key's value.
//   - int: the version read.
//   - error: a body that does not decode, or a key that is missing or not a
//     string.
func decodeKV(body []byte, key string) (secret.Secret, int, error) {
	var response kvResponse

	err := json.Unmarshal(body, &response)
	if err != nil {
		return "", 0, fmt.Errorf("decode secret: %w", err)
	}

	if response.Data == nil || response.Data.Data == nil {
		return "", 0, errNoData
	}

	value, ok := response.Data.Data[key]
	if !ok {
		return "", 0, fmt.Errorf("%w: %q", errNoKey, key)
	}

	text, ok := value.(string)
	if !ok {
		return "", 0, fmt.Errorf("%w: %q", errNotString, key)
	}

	return secret.Secret(text), response.Data.Metadata.Version, nil
}

// decodeErrors returns Vault's error messages from an error body. It joins
// them and cuts them short. A body that does not decode gives "".
//
// Parameters:
//   - body: the response body.
//
// Returns:
//   - string: the messages.
func decodeErrors(body []byte) string {
	var response errorResponse

	if json.Unmarshal(body, &response) != nil {
		return ""
	}

	message := strings.Join(response.Errors, "; ")
	if len(message) > maxErrorLength {
		message = message[:maxErrorLength] + "..."
	}

	return message
}
