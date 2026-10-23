// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"bytes"
	"fmt"
)

// CSS writes the colors as a stylesheet that sets every token on the root
// element. Each value is a color gpsu parsed. The stylesheet therefore holds
// nothing an admin typed.
//
// Returns:
//   - []byte: the stylesheet.
func (r *Resolved) CSS() []byte {
	var sheet bytes.Buffer

	sheet.WriteString(":root {\n")

	for _, token := range tokens {
		fmt.Fprintf(&sheet, "  --gpsu-%s: %s;\n", token, r.Colors[token].Hex())
	}

	scheme := Light
	if r.Kind == Dark {
		scheme = Dark
	}

	fmt.Fprintf(&sheet, "\n  color-scheme: %s;\n}\n", scheme)

	return sheet.Bytes()
}
