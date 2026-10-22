// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/assets"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestSignedOut covers the signed-out page with its stylesheet and version.
// It links to sign in again.
func TestSignedOut(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, SignedOut("v0.4.0"))
	assert.Contains(t, html, "<title>Signed out · gpsu</title>")
	assert.Contains(t, html, assets.Path("app.css"))
	assert.Contains(t, html, `href="/auth/login"`)
	assert.Contains(t, html, "gpsu v0.4.0")
}
