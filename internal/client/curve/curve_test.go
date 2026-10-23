// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package curve

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// quiet is the curve the tests import.
var quiet = curve.Curve{{Temp: 45, Percent: 10}, {Temp: 72, Percent: 50}}

// fakeAPI serves a server's curve routes. It records each request.
type fakeAPI struct {
	// calls are the method, path, and body of each request.
	calls []string
}

// ServeHTTP answers a request.
//
// Parameters:
//   - writer: the response.
//   - request: the request.
func (f *fakeAPI) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	body, _ := io.ReadAll(request.Body)
	f.calls = append(f.calls, request.Method+" "+request.URL.Path+" "+string(body))

	switch request.URL.Path {
	case "/api/v1/servers/r730xd/curve", "/api/v1/servers/r730xd/curve/pin",
		"/api/v1/servers/r730xd/curve/rollback", "/api/v1/servers/r730xd/curve/learning":
	default:
		writer.WriteHeader(http.StatusNotFound)

		return
	}

	var reply any

	switch request.Method {
	case http.MethodGet:
		reply = rest.CurveView{Active: quiet, Configured: quiet}
	case http.MethodPut:
		reply = rest.CurveRevision{ID: 4, Curve: quiet}
	default:
		writer.WriteHeader(http.StatusNoContent)

		return
	}

	err := json.NewEncoder(writer).Encode(reply)
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
	}
}

// serve returns the service and the config of a fake API. One of its files
// is a curve. Another is not. Any other name cannot be read.
//
// Parameters:
//   - t: the test.
//   - api: the fake API.
//
// Returns:
//   - *Service: the service.
//   - client.Config: the config.
func serve(t *testing.T, api *fakeAPI) (*Service, client.Config) {
	t.Helper()

	server := httptest.NewServer(api)
	t.Cleanup(server.Close)

	base, err := url.Parse(server.URL)
	require.NoError(t, err)

	files := map[string]string{
		"curve.yaml": "curve:\n  - temp: 45\n    percent: 10\n  - temp: 72\n    percent: 50\n",
		"other.yaml": "policy: {}\n",
	}

	readFile := func(name string) ([]byte, error) {
		text, ok := files[name]
		if !ok {
			return nil, errors.New("no such file")
		}

		return []byte(text), nil
	}

	return New(server.Client(), readFile), client.Config{Server: base, Tokens: client.Static("gpsu_secret")}
}

// TestService covers each request. Show reads the curve. Import sends the
// file's curve with the reason. Rollback sends the revision. Pinning and
// learning need no body.
func TestService(t *testing.T) {
	t.Parallel()

	api := &fakeAPI{}
	service, cfg := serve(t, api)

	view, err := service.Show(t.Context(), cfg, "r730xd")
	require.NoError(t, err)
	assert.Equal(t, quiet, view.Active)

	revision, err := service.Import(t.Context(), cfg, "r730xd", "curve.yaml", "quieter")
	require.NoError(t, err)
	assert.Equal(t, int64(4), revision.ID)

	require.NoError(t, service.Rollback(t.Context(), cfg, "r730xd", 0))
	require.NoError(t, service.Pin(t.Context(), cfg, "r730xd"))
	require.NoError(t, service.Unpin(t.Context(), cfg, "r730xd"))
	require.NoError(t, service.Learn(t.Context(), cfg, "r730xd"))
	require.NoError(t, service.Unlearn(t.Context(), cfg, "r730xd"))

	assert.Equal(t, []string{
		"GET /api/v1/servers/r730xd/curve ",
		`PUT /api/v1/servers/r730xd/curve {"reason":"quieter","curve":[{"temp":45,"percent":10},` +
			`{"temp":72,"percent":50}]}`,
		`POST /api/v1/servers/r730xd/curve/rollback {"revision":0}`,
		"PUT /api/v1/servers/r730xd/curve/pin ",
		"DELETE /api/v1/servers/r730xd/curve/pin ",
		"PUT /api/v1/servers/r730xd/curve/learning ",
		"DELETE /api/v1/servers/r730xd/curve/learning ",
	}, api.calls)
}

// TestServiceFails covers files that cannot be imported. One cannot be read.
// Another is not a curve. It also covers each request gpsu refuses.
func TestServiceFails(t *testing.T) {
	t.Parallel()

	service, cfg := serve(t, &fakeAPI{})

	_, err := service.Import(t.Context(), cfg, "r730xd", "missing.yaml", "")
	require.ErrorContains(t, err, "read missing.yaml")

	_, err = service.Import(t.Context(), cfg, "r730xd", "other.yaml", "")
	require.ErrorContains(t, err, "other.yaml is not a curve")

	_, err = service.Show(t.Context(), cfg, "r720")
	require.ErrorIs(t, err, client.ErrNotFound)

	_, err = service.Import(t.Context(), cfg, "r720", "curve.yaml", "")
	require.ErrorIs(t, err, client.ErrNotFound)

	require.ErrorIs(t, service.Rollback(t.Context(), cfg, "r720", 1), client.ErrNotFound)
	require.ErrorIs(t, service.Pin(t.Context(), cfg, "r720"), client.ErrNotFound)
	require.ErrorIs(t, service.Unpin(t.Context(), cfg, "r720"), client.ErrNotFound)
	require.ErrorIs(t, service.Learn(t.Context(), cfg, "r720"), client.ErrNotFound)
	require.ErrorIs(t, service.Unlearn(t.Context(), cfg, "r720"), client.ErrNotFound)
}
