// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package credentials

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/adrg/xdg"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Credentials are a sign-in to one gpsu server.
type Credentials struct {
	// Expiry is when the access token expires.
	Expiry time.Time

	// Server is the gpsu server's base URL.
	Server string

	// Issuer is the identity provider's issuer URL.
	Issuer string

	// ClientID is the public client signed in through.
	ClientID string

	// TokenURL is the provider's token endpoint, for refreshes.
	TokenURL string

	// AccessToken is sent as the bearer token.
	AccessToken secret.Secret

	// RefreshToken gets a new access token.
	RefreshToken secret.Secret
}

// Store keeps credentials in one file.
type Store struct {
	// path is the file.
	path string
}

// wire is the file's form. It holds the tokens as plain strings, since
// [secret.Secret] redacts itself in JSON.
type wire struct {
	// Expiry is when the access token expires.
	Expiry time.Time `json:"expiry"`

	// Server is the gpsu server's base URL.
	Server string `json:"server"`

	// Issuer is the identity provider's issuer URL.
	Issuer string `json:"issuer"`

	// ClientID is the public client signed in through.
	ClientID string `json:"clientId"`

	// TokenURL is the provider's token endpoint.
	TokenURL string `json:"tokenUrl"`

	// AccessToken is sent as the bearer token.
	AccessToken string `json:"accessToken"`

	// RefreshToken gets a new access token.
	RefreshToken string `json:"refreshToken"`
}

// Permissions of the file and its directory, so only the user may read
// them.
const (
	// fileMode is the file's mode.
	fileMode = 0o600

	// dirMode is the directory's mode.
	dirMode = 0o700
)

// fileName is the file's path under the XDG state directory.
const fileName = "gpsu/credentials.json"

// ErrSignedOut reports that no sign-in is kept.
var ErrSignedOut = errors.New("credentials: not signed in")

// DefaultPath returns the file under the user's XDG state directory.
//
// Returns:
//   - string: the path.
func DefaultPath() string {
	return filepath.Join(xdg.StateHome, filepath.FromSlash(fileName))
}

// NewStore returns a store of one file.
//
// Parameters:
//   - path: the file.
//
// Returns:
//   - *Store: the store.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// Delete forgets the sign-in. Forgetting none is not an error.
//
// Returns:
//   - error: a file that cannot be removed.
func (s *Store) Delete() error {
	err := os.Remove(s.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("credentials: delete: %w", err)
	}

	return nil
}

// Load reads the sign-in.
//
// Returns:
//   - Credentials: the sign-in.
//   - error: [ErrSignedOut] for no file, or a file that cannot be read.
func (s *Store) Load() (Credentials, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return Credentials{}, ErrSignedOut
	}

	if err != nil {
		return Credentials{}, fmt.Errorf("credentials: read: %w", err)
	}

	var stored wire

	err = json.Unmarshal(data, &stored)
	if err != nil {
		return Credentials{}, fmt.Errorf("credentials: %s is not a sign-in: %w", s.path, err)
	}

	return Credentials{
		Expiry: stored.Expiry, Server: stored.Server, Issuer: stored.Issuer, ClientID: stored.ClientID,
		TokenURL: stored.TokenURL, AccessToken: secret.Secret(stored.AccessToken),
		RefreshToken: secret.Secret(stored.RefreshToken),
	}, nil
}

// Path returns the file.
//
// Returns:
//   - string: the path.
func (s *Store) Path() string {
	return s.path
}

// Save replaces the sign-in. The file is written whole beside its place,
// then renamed into it, so a crash never leaves half a file.
//
// Parameters:
//   - credentials: the sign-in.
//
// Returns:
//   - error: a file that cannot be written.
func (s *Store) Save(credentials *Credentials) error {
	data, err := json.Marshal(wire{
		Expiry: credentials.Expiry, Server: credentials.Server, Issuer: credentials.Issuer,
		ClientID: credentials.ClientID, TokenURL: credentials.TokenURL,
		AccessToken: credentials.AccessToken.Reveal(), RefreshToken: credentials.RefreshToken.Reveal(),
	})
	if err != nil {
		return fmt.Errorf("credentials: encode: %w", err)
	}

	dir := filepath.Dir(s.path)

	err = os.MkdirAll(dir, dirMode)
	if err != nil {
		return fmt.Errorf("credentials: create %s: %w", dir, err)
	}

	temp, err := os.CreateTemp(dir, ".credentials-*")
	if err != nil {
		return fmt.Errorf("credentials: write: %w", err)
	}

	defer os.Remove(temp.Name())

	err = errors.Join(temp.Chmod(fileMode), write(temp, data), temp.Close())
	if err != nil {
		return fmt.Errorf("credentials: write: %w", err)
	}

	err = os.Rename(temp.Name(), s.path)
	if err != nil {
		return fmt.Errorf("credentials: write: %w", err)
	}

	return nil
}

// write writes all of data.
//
// Parameters:
//   - file: the file.
//   - data: the bytes.
//
// Returns:
//   - error: a failed write.
func write(file *os.File, data []byte) error {
	_, err := file.Write(data)

	return err //nolint:wrapcheck // Save wraps it with errors.Join.
}
