// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package layout

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/assets"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestNotice covers a notice page. It names what happened in its title and
// heading. It says what to do and links there.
func TestNotice(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, Notice(&NoticePage{
		Title: "This page expired", Message: "gpsu didn't accept the form. Reload the page and try again.",
		Link: "/servers/r730xd", LinkLabel: "Reload the page",
	}, "v0.4.0"))
	assert.Contains(t, html, "<title>This page expired · gpsu</title>")
	assert.Contains(t, html, assets.Path("app.css"))
	assert.Contains(t, html, `<h1 class="page-title text-center">This page expired</h1>`)
	assert.Contains(t, html, "gpsu didn&#39;t accept the form. Reload the page and try again.")
	assert.Contains(t, html, `href="/servers/r730xd"`)
	assert.Contains(t, html, "Reload the page</a>")
	assert.Contains(t, html, "gpsu v0.4.0")
}
