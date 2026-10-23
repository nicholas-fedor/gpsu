// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package uitest

import (
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/require"
)

// Render renders a component to a string. It fails the test on an error.
//
// Parameters:
//   - tb: the test.
//   - component: the component.
//
// Returns:
//   - string: the HTML.
func Render(tb testing.TB, component templ.Component) string {
	tb.Helper()

	return RenderIn(tb.Context(), tb, component)
}

// RenderIn renders a component with a context. It fails the test on an
// error.
//
// Parameters:
//   - ctx: the context the component reads.
//   - tb: the test.
//   - component: the component.
//
// Returns:
//   - string: the HTML.
func RenderIn(ctx context.Context, tb testing.TB, component templ.Component) string {
	tb.Helper()

	var html strings.Builder

	require.NoError(tb, component.Render(ctx, &html))

	return html.String()
}
