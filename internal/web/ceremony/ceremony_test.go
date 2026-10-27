// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ceremony

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/session"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/factors"
)

// errBroken is a failure to start a ceremony.
var errBroken = errors.New("broken")

// TestSendTake covers a ceremony's session. Send keeps it and answers with
// the options. Take returns it once. A ceremony gpsu cannot offer is a 404.
// Another failure is the server's.
func TestSendTake(t *testing.T) {
	t.Parallel()

	app := fiber.New()
	app.Use(session.New())

	var failure error

	app.Post("/begin", func(c fiber.Ctx) error {
		return Send(c, Register, factors.Ceremony{Options: []byte(`{"challenge":"c"}`), Session: []byte("kept")},
			failure)
	})
	app.Post("/finish", func(c fiber.Ctx) error {
		first, second := Take(c, Register), Take(c, Register)

		return c.SendString(string(first) + "|" + string(second))
	})

	begin, err := app.Test(httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/begin", http.NoBody))
	require.NoError(t, err)

	defer begin.Body.Close()

	options, err := io.ReadAll(begin.Body)
	require.NoError(t, err)
	assert.JSONEq(t, `{"challenge":"c"}`, string(options))
	assert.Equal(t, "no-store", begin.Header.Get("Cache-Control"))

	finish := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/finish", http.NoBody)
	for _, cookie := range begin.Cookies() {
		finish.AddCookie(cookie)
	}

	answered, err := app.Test(finish)
	require.NoError(t, err)

	defer answered.Body.Close()

	taken, err := io.ReadAll(answered.Body)
	require.NoError(t, err)
	assert.Equal(t, "kept|", string(taken), "a ceremony is answered once")

	for _, tc := range []struct {
		err    error
		status int
	}{
		{err: factors.ErrNoPasskeys, status: http.StatusNotFound},
		{err: errBroken, status: http.StatusInternalServerError},
	} {
		failure = tc.err

		reply, err := app.Test(httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/begin", http.NoBody))
		require.NoError(t, err)
		assert.Equal(t, tc.status, reply.StatusCode)
		require.NoError(t, reply.Body.Close())
	}
}
