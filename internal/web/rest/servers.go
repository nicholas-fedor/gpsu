// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"fmt"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/csrf"
	"github.com/gofiber/fiber/v3/middleware/sse"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
)

// Me is the signed-in user as /api/v1/me shows them.
type Me struct {
	// Access is what the user's role may do.
	Access access.Policy `json:"access"`

	// Via is how the request authenticated.
	Via users.Via `json:"via"`

	// CSRFToken is the token a browser sends with requests that change
	// something, or "" for a bearer token.
	CSRFToken string `json:"csrfToken,omitempty"`

	// User is the user.
	User users.User `json:"user"`

	// ReadOnly reports a personal API token that may only read.
	ReadOnly bool `json:"readOnly"`
}

// ServerStatus is a server and its latest sample.
type ServerStatus struct {
	// Latest is the latest sample, or nil before the first tick.
	Latest *live.Sample `json:"latest"`

	// Override is the active override, or nil for none.
	Override *control.Override `json:"override"`

	// Server is the server.
	Server live.Server `json:"server"`
}

// HistoryPage is a server's history over a span.
type HistoryPage struct {
	// From is the span's start.
	From time.Time `json:"from"`

	// To is the span's end.
	To time.Time `json:"to"`

	// Resolution is "raw" for every tick, or "5m" for five-minute summaries.
	Resolution string `json:"resolution"`

	// Points are the history from oldest to newest.
	Points []store.Point `json:"points"`
}

// History resolutions.
const (
	// resolutionRaw is every tick.
	resolutionRaw = "raw"

	// resolutionRollup is five-minute summaries.
	resolutionRollup = "5m"
)

// History limits.
const (
	// defaultSpan is the history shown without from and to.
	defaultSpan = time.Hour

	// rawSpanLimit is the longest span read from raw ticks by default.
	rawSpanLimit = 24 * time.Hour

	// pointLimit is the most points one response returns.
	pointLimit = 10000

	// streamRetry is how long a browser waits to reconnect a dropped event
	// stream.
	streamRetry = 3 * time.Second

	// defaultAuditLimit is how many audit events a response returns by
	// default.
	defaultAuditLimit = 100

	// maxAuditLimit is the most audit events one response returns.
	maxAuditLimit = 1000
)

// Responses of bad requests.
var (
	// errUnknownServer is a server gpsu does not control.
	errUnknownServer = fiber.NewError(fiber.StatusNotFound, "unknown server")

	// errBadSpan is a history span that does not parse or is backwards.
	errBadSpan = fiber.NewError(fiber.StatusBadRequest, "from and to must be RFC 3339 times, from before to")

	// errBadResolution is a resolution other than raw or 5m.
	errBadResolution = fiber.NewError(fiber.StatusBadRequest, "resolution must be raw or 5m")

	// errClosing is an event stream opened while the server shuts down.
	errClosing = fiber.NewError(fiber.StatusServiceUnavailable, "shutting down")
)

// auditLog serves the newest audit events. ?limit= sets how many.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query.
func (s *API) auditLog(c fiber.Ctx) error {
	limit := min(max(fiber.Query(c, "limit", defaultAuditLimit), 1), maxAuditLimit)

	events, err := s.deps.History.Events(c.Context(), limit)
	if err != nil {
		return fmt.Errorf("read audit log: %w", err)
	}

	return c.JSON(events)
}

// events returns the handler of the live event stream. Every sample goes out
// as an event named "sample". The latest one can go out again when its server's
// handoff changes. The caller is read before the stream starts.
// The stream then runs on its own while the middleware around the handler
// finishes with the request.
//
// Returns:
//   - fiber.Handler: the handler.
func (s *API) events() fiber.Handler {
	return func(c fiber.Ctx) error {
		if s.deps.Live.Closed() {
			return errClosing
		}

		return s.stream(authz.CallerOf(c).User.Subject)(c)
	}
}

// stream returns a caller's live event stream. The retry hint is its first
// frame. That also sends the response headers at once rather than with the
// first heartbeat.
//
// Parameters:
//   - subject: the caller.
//
// Returns:
//   - fiber.Handler: the stream.
func (s *API) stream(subject string) fiber.Handler {
	return sse.New(sse.Config{Retry: streamRetry, Handler: func(_ fiber.Ctx, stream *sse.Stream) error {
		samples, unsubscribe, ok := s.deps.Live.Subscribe(subject)
		if !ok {
			return nil
		}

		defer unsubscribe()

		for {
			select {
			case sample, open := <-samples:
				if !open {
					return nil
				}

				err := stream.Event(sse.Event{Name: "sample", Data: sample, ID: "", Retry: 0})
				if err != nil {
					return err
				}
			case <-stream.Done():
				return nil
			}
		}
	}})
}

// history serves a server's history. ?from= and ?to= (RFC 3339) set the span.
// It is the last hour by default. ?resolution= is raw or 5m. It defaults to
// raw for a span up to a day. Beyond a day it defaults to 5m.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 or 404 for a bad request, or a failed query.
func (s *API) history(c fiber.Ctx) error {
	span, resolution, err := s.spanOf(c)
	if err != nil {
		return err
	}

	var points []store.Point

	switch resolution {
	case resolutionRaw:
		points, err = s.deps.History.Samples(c.Context(), span)
	case resolutionRollup:
		points, err = s.deps.History.Rollups(c.Context(), span)
	default:
		return errBadResolution
	}

	if err != nil {
		return fmt.Errorf("read history: %w", err)
	}

	return c.JSON(HistoryPage{From: span.From, To: span.To, Resolution: resolution, Points: points})
}

// me serves the signed-in user with the CSRF token of a browser session.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failure to write.
func (s *API) me(c fiber.Ctx) error {
	caller := authz.CallerOf(c)

	return c.JSON(Me{
		Access: caller.Access, Via: caller.Via, CSRFToken: csrf.TokenFromContext(c), User: caller.User,
		ReadOnly: caller.ReadOnly,
	})
}

// server serves one server's status.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a server gpsu does not control.
func (s *API) server(c fiber.Ctx) error {
	server, ok := s.deps.Live.Server(c.Params("name"))
	if !ok {
		return errUnknownServer
	}

	return c.JSON(s.status(c, server))
}

// servers serves every server's status.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failure to write.
func (s *API) servers(c fiber.Ctx) error {
	statuses := make([]ServerStatus, 0, len(s.deps.Live.Servers()))
	for _, server := range s.deps.Live.Servers() {
		statuses = append(statuses, s.status(c, server))
	}

	return c.JSON(statuses)
}

// spanOf reads a history request's server, span, and resolution. The span
// starts no earlier than the caller's role may look back from now.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - store.Span: the server and span.
//   - string: the resolution.
//   - error: a 400 or 404 for a bad request.
func (s *API) spanOf(c fiber.Ctx) (store.Span, string, error) {
	name := c.Params("name")
	if _, ok := s.deps.Live.Server(name); !ok {
		return store.Span{}, "", errUnknownServer
	}

	to, err := queryTime(c, "to", s.now())
	if err != nil {
		return store.Span{}, "", errBadSpan
	}

	from, err := queryTime(c, "from", to.Add(-defaultSpan))
	if err != nil || !from.Before(to) {
		return store.Span{}, "", errBadSpan
	}

	if earliest := s.now().Add(-authz.CallerOf(c).Access.Clamp(s.now().Sub(from))); from.Before(earliest) {
		from = earliest
		if from.After(to) {
			from = to
		}
	}

	resolution := c.Query("resolution", resolutionRaw)
	if c.Query("resolution") == "" && to.Sub(from) > rawSpanLimit {
		resolution = resolutionRollup
	}

	return store.Span{From: from, To: to, Server: name, Limit: pointLimit}, resolution, nil
}

// now returns the current time.
//
// Returns:
//   - [time.Time]: the time.
func (*API) now() time.Time {
	return time.Now()
}

// status pairs a server with its latest sample. Who set an override is left
// out for a role that may not see it.
//
// Parameters:
//   - c: the request.
//   - server: the server.
//
// Returns:
//   - ServerStatus: its status.
func (s *API) status(c fiber.Ctx, server live.Server) ServerStatus {
	status := ServerStatus{
		Latest: s.deps.Live.Latest(server.Name), Override: s.deps.Overrides.Get(server.Name), Server: server,
	}

	if status.Override != nil && !authz.CallerOf(c).Access.Can(access.SeeOverrideActors) {
		hidden := *status.Override

		hidden.Actor = ""
		status.Override = &hidden
	}

	return status
}

// queryTime reads an RFC 3339 time from the query.
//
// Parameters:
//   - c: the request.
//   - key: the parameter.
//   - fallback: the time when the parameter is absent.
//
// Returns:
//   - [time.Time]: the time.
//   - error: a time that does not parse.
func queryTime(c fiber.Ctx, key string, fallback time.Time) (time.Time, error) {
	value := c.Query(key)
	if value == "" {
		return fallback, nil
	}

	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: %w", key, err)
	}

	return parsed, nil
}
