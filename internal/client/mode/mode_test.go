// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package mode

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// expires is when the overrides the fake API sets end.
var expires = time.Date(2026, time.October, 22, 15, 0, 0, 0, time.UTC)

// fakeAPI serves the override routes a mode change calls. It records each
// request and each override set. Any other server is not found.
type fakeAPI struct {
	// set are the override requests in order.
	set []rest.OverrideRequest

	// calls are the method and path of each request.
	calls []string

	// handAll is how long handing all off lasts. It is written the way the API
	// writes it.
	handAll string
}

// ServeHTTP answers a request.
//
// Parameters:
//   - writer: the response.
//   - request: the request.
func (f *fakeAPI) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	f.calls = append(f.calls, request.Method+" "+request.URL.Path)

	switch request.Method + " " + request.URL.Path {
	case "GET /api/v1/overrides":
		f.reply(writer, rest.OverrideChoices{
			Start: "2h0m0s", Longest: "24h0m0s", HandAll: f.handAll, Presets: []string{"2h0m0s"},
		})
	case "PUT /api/v1/servers/r730xd/override":
		var body rest.OverrideRequest

		data, _ := io.ReadAll(request.Body)
		_ = json.Unmarshal(data, &body)
		f.set = append(f.set, body)

		f.reply(writer, control.Override{Expires: expires, Actor: "nick", Kind: body.Kind, Percent: body.Percent})
	case "DELETE /api/v1/servers/r730xd/override", "POST /api/v1/servers/hand-all":
		writer.WriteHeader(http.StatusNoContent)
	default:
		writer.WriteHeader(http.StatusNotFound)
	}
}

// reply writes a JSON response. It writes a 500 when it cannot.
//
// Parameters:
//   - writer: the response.
//   - value: the body.
func (*fakeAPI) reply(writer http.ResponseWriter, value any) {
	err := json.NewEncoder(writer).Encode(value)
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
	}
}

// serve returns the service and the config of a fake API.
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

	return New(server.Client()), client.Config{Server: base, Tokens: client.Static("gpsu_secret")}
}

// TestChangeOverride covers setting overrides. A fixed speed asks for its
// percent. A hand-off asks for none. A duration given is used. Without one,
// the override lasts as long as the admin's default.
func TestChangeOverride(t *testing.T) {
	t.Parallel()

	api := &fakeAPI{handAll: "1h0m0s"}
	service, cfg := serve(t, api)

	result, err := service.Change(t.Context(), cfg, Request{Server: "r730xd", Mode: ModeFixed, Percent: 40, For: 0})
	require.NoError(t, err)
	assert.Equal(t, Result{Until: expires, Server: "r730xd", Mode: ModeFixed, Percent: 40, For: 0}, result)

	_, err = service.Change(t.Context(), cfg,
		Request{Server: "r730xd", Mode: ModeIDRAC, Percent: 0, For: 30 * time.Minute})
	require.NoError(t, err)

	assert.Equal(t, []rest.OverrideRequest{
		{Kind: control.OverrideFixed, Duration: "2h0m0s", Percent: 40},
		{Kind: control.OverrideAuto, Duration: "30m0s", Percent: 0},
	}, api.set)
	assert.Equal(t, []string{
		"GET /api/v1/overrides", "PUT /api/v1/servers/r730xd/override", "PUT /api/v1/servers/r730xd/override",
	}, api.calls)
}

// TestChangeCurveAndAll covers ending an override. It also covers handing
// every server to the iDRAC for the admin's default.
func TestChangeCurveAndAll(t *testing.T) {
	t.Parallel()

	api := &fakeAPI{handAll: "1h0m0s"}
	service, cfg := serve(t, api)

	result, err := service.Change(t.Context(), cfg, Request{Server: "r730xd", Mode: ModeCurve, Percent: 0, For: 0})
	require.NoError(t, err)
	assert.Equal(t, ModeCurve, result.Mode)

	result, err = service.Change(t.Context(), cfg, Request{Server: "", Mode: ModeIDRAC, Percent: 0, For: 0})
	require.NoError(t, err)
	assert.Equal(t, Result{Until: time.Time{}, Server: "", Mode: ModeIDRAC, Percent: 0, For: time.Hour}, result)
}

// TestChangeFails covers each request that fails and a hand-off duration the
// API garbles.
func TestChangeFails(t *testing.T) {
	t.Parallel()

	service, cfg := serve(t, &fakeAPI{handAll: "soon"})

	_, err := service.Change(t.Context(), cfg, Request{Server: "", Mode: ModeIDRAC, Percent: 0, For: 0})
	require.ErrorIs(t, err, client.ErrRefused)

	for _, request := range []Request{
		{Server: "r720", Mode: ModeCurve, Percent: 0, For: 0},
		{Server: "r720", Mode: ModeFixed, Percent: 40, For: time.Hour},
	} {
		_, err = service.Change(t.Context(), cfg, request)
		require.ErrorIs(t, err, client.ErrNotFound, "%+v", request.Mode)
	}

	gone, base := New(nil), cfg.Server.JoinPath("gone")
	base.Host = "127.0.0.1:1"

	for _, request := range []Request{
		{Server: "", Mode: ModeIDRAC, Percent: 0, For: 0},
		{Server: "r730xd", Mode: ModeFixed, Percent: 40, For: 0},
	} {
		_, err = gone.Change(t.Context(), client.Config{Server: base, Tokens: cfg.Tokens}, request)
		require.ErrorIs(t, err, client.ErrUnreachable)
	}
}
