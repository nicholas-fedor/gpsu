// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package secret

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// File is a secret kept in a file. One example is a mounted Docker or
// Kubernetes secret. It is read again each time it is resolved. A secret
// rotated in the file therefore takes effect at its next use.
type File struct {
	// Read reads the file.
	Read func(name string) ([]byte, error)

	// Path is the file.
	Path string
}

// ErrEmpty reports a secret file that holds nothing.
var ErrEmpty = errors.New("secret: file is empty")

// Resolve reads the secret from the file. A trailing line break is dropped.
//
// Returns:
//   - Secret: the secret.
//   - error: a failure to read the file, or [ErrEmpty].
func (f File) Resolve(context.Context) (Secret, error) {
	contents, err := f.Read(f.Path)
	if err != nil {
		return "", fmt.Errorf("secret: read %s: %w", f.Path, err)
	}

	value := strings.TrimRight(string(contents), "\r\n")
	if value == "" {
		return "", fmt.Errorf("%w: %s", ErrEmpty, f.Path)
	}

	return Secret(value), nil
}
