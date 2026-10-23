// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package uitest

import (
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

	var html strings.Builder

	require.NoError(tb, component.Render(tb.Context(), &html))

	return html.String()
}
