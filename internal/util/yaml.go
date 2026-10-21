// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package util

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"
)

// ErrYAML reports YAML that does not decode strictly into its target.
var ErrYAML = errors.New("invalid YAML")

// DecodeYAML decodes exactly one YAML document into out, strictly: the input
// must be UTF-8, every key must match a field, no key may repeat, and nothing
// may follow the document.
//
// Parameters:
//   - data: the YAML text.
//   - out: a pointer to the value to fill.
//
// Returns:
//   - error: [ErrYAML] describing the first problem.
func DecodeYAML(data []byte, out any) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("%w: not UTF-8", ErrYAML)
	}

	loader, err := yaml.NewLoader(bytes.NewReader(data), yaml.WithKnownFields(), yaml.WithUniqueKeys())
	if err != nil {
		return fmt.Errorf("%w: %w", ErrYAML, err)
	}

	err = loader.Load(out)
	if errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: no document", ErrYAML)
	}

	if err != nil {
		return fmt.Errorf("%w: %w", ErrYAML, err)
	}

	var extra yaml.Node

	err = loader.Load(&extra)
	if !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: more than one document", ErrYAML)
	}

	return nil
}
