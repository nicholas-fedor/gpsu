// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/web/ui/uitest"
)

// TestHeader covers the Settings pages' title and tabs. The tab shown is
// marked.
func TestHeader(t *testing.T) {
	t.Parallel()

	html := uitest.Render(t, header([]Tab{
		{Label: "Access", Href: "/settings/access", Active: true}, {Label: "Backups", Href: "/settings/backups"},
	}))
	assert.Contains(t, html, "<h1")
	assert.Contains(t, html, `href="/settings/access" class="whitespace-nowrap rounded-md px-3 py-1 bg-surface`)
	assert.Contains(t, html, `aria-current="page">Access`)
	assert.Contains(t, html, `href="/settings/backups"`)
}

// TestBanners covers a change's error and its confirmation. Each shows only
// when there is one.
func TestBanners(t *testing.T) {
	t.Parallel()

	assert.Contains(t, uitest.Render(t, banners("Nothing changed.", "")), `role="alert"`)
	assert.Contains(t, uitest.Render(t, banners("", "Saved.")), `role="status"`)
	assert.Empty(t, uitest.Render(t, banners("", "")))
}
