// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client"
)

// TestReport covers reading the servers. The report holds each server and
// when it was read. A refused request is an error.
func TestReport(t *testing.T) {
	t.Parallel()

	answer := `[{"server":{"name":"r730xd","intervalSeconds":10,"passive":false},"latest":null,"override":null}]`
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer gpsu_good" {
			writer.WriteHeader(http.StatusUnauthorized)

			return
		}

		_, _ = writer.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)

	base, err := url.Parse(server.URL)
	require.NoError(t, err)

	at := time.Unix(1_000_000, 0)
	service := New(server.Client())
	service.now = func() time.Time { return at }

	report, err := service.Report(t.Context(), client.Config{Server: base, Tokens: client.Static("gpsu_good")})
	require.NoError(t, err)
	assert.Equal(t, at, report.At)
	require.Len(t, report.Servers, 1)
	assert.Equal(t, "r730xd", report.Servers[0].Server.Name)

	_, err = service.Report(t.Context(), client.Config{Server: base, Tokens: client.Static("gpsu_bad")})
	require.ErrorIs(t, err, client.ErrUnauthorized)
}
