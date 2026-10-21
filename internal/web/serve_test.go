// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// TestServeStreamsAndShutsDown covers the API on a real listener: an event
// stream receives a recorded sample, and Shutdown ends the open stream and
// returns promptly instead of waiting on it.
func TestServeStreamsAndShutsDown(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	served := make(chan error, 1)

	go func() { served <- fix.app.Serve(listener) }()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
		"http://"+listener.Addr().String()+"/api/v1/events", http.NoBody)
	require.NoError(t, err)

	request.Host = "gpsu.example"
	request.Header = fix.bearer(t, "viewers")

	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)

	defer response.Body.Close()

	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Equal(t, "text/event-stream", response.Header.Get("Content-Type"))

	lines := bufio.NewScanner(response.Body)
	received, sent := make(chan struct{}), make(chan struct{})

	go func() {
		defer close(sent)

		// The stream subscribes once its handler runs, so record until a
		// sample arrives.
		for {
			fix.app.deps.Live.Record("r730xd", &control.Sample{Time: time.Unix(2000, 0), Mode: control.ModeAuto})

			select {
			case <-received:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()

	var event, data string

	for lines.Scan() {
		line := lines.Text()
		if name, ok := strings.CutPrefix(line, "event: "); ok {
			event = name
		}

		if payload, ok := strings.CutPrefix(line, "data: "); ok && event == "sample" {
			data = payload

			break
		}
	}

	close(received)
	assert.Contains(t, data, `"server":"r730xd"`)

	start := time.Now()
	require.NoError(t, fix.app.Shutdown())
	assert.Less(t, time.Since(start), shutdownTimeout, "the open stream does not hold up shutdown")
	require.NoError(t, <-served)

	<-sent
}

// TestEventsWhileClosing covers a stream opened during shutdown.
func TestEventsWhileClosing(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.app.deps.Live.Close()

	response, _ := fix.do(t, http.MethodGet, "/api/v1/events", fix.bearer(t, "viewers"))
	assert.Equal(t, http.StatusServiceUnavailable, response.StatusCode)
}

// TestUnexpectedError covers a handler failing with an error of its own: the
// client sees only an internal error.
func TestUnexpectedError(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.app.app.Get("/fail", func(fiber.Ctx) error { return errors.New("database password is hunter2") })

	response, body := fix.do(t, http.MethodGet, "/fail", nil)
	assert.Equal(t, http.StatusInternalServerError, response.StatusCode)
	assert.NotContains(t, body, "hunter2")
}

// TestAuditLimit covers the audit log's limit parameter.
func TestAuditLimit(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	admin := fix.bearer(t, "admins")

	fix.signIn(t, "/", "viewers")
	fix.signIn(t, "/", "viewers")

	response, body := fix.do(t, http.MethodGet, "/api/v1/audit?limit=1", admin)
	require.Equal(t, http.StatusOK, response.StatusCode)

	var events []map[string]any

	decode(t, body, &events)
	assert.Len(t, events, 1)
}
