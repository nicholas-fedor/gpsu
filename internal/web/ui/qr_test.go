// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestQRCode covers drawing a key URI as a QR code. The code has its quiet
// zone and a label for screen readers. A row's dark modules side by side
// draw as one run. Text too long for a QR code draws
// nothing.
func TestQRCode(t *testing.T) {
	t.Parallel()

	uri := "otpauth://totp/gpsu:nick?secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP&issuer=gpsu"

	path, size, err := qrPath(uri)
	require.NoError(t, err)
	assert.Equal(t, 0, (size-2*qrQuietZone-21)%4, "a QR code is 21 modules plus 4 per version")
	assert.True(t, strings.HasPrefix(path, "M4 4h7v1h-7z"),
		"the top-left finder's top row is one run inside the quiet zone")

	html := uitest.Render(t, QRCode(uri, "QR code of the key"))
	assert.Contains(t, html, `aria-label="QR code of the key"`)
	assert.Contains(t, html, `fill="#000000"`)

	assert.Empty(t, uitest.Render(t, QRCode(strings.Repeat("x", 5000), "too long")))
}
