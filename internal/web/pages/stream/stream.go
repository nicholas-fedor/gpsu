// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package stream

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/sse"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/server"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// Deps are what the stream draws from.
type Deps struct {
	// Frame reads preferences and says who controls each server's fans.
	Frame *frame.Frame

	// Live is the servers' live state.
	Live *live.Hub

	// Configs are each server's configuration, by name.
	Configs map[string]control.Config
}

// Stream serves the pages' live stream.
type Stream struct {
	// deps are what the stream draws from.
	deps Deps
}

// liveRetry is how long a browser waits before following the stream again.
const liveRetry = 3 * time.Second

// New returns the live stream.
//
// Parameters:
//   - deps: what it draws from.
//
// Returns:
//   - *Stream: the stream.
func New(deps Deps) *Stream {
	return &Stream{deps: deps}
}

// Register installs the stream's route.
//
// Parameters:
//   - router: where the route goes, behind the sign-in handlers.
func (s *Stream) Register(router frame.Router) {
	router.Get("/live", s.handler())
}

// follow sends each sample's page fragments down a stream until the samples
// end or the browser leaves.
//
// Parameters:
//   - ctx: cancellation.
//   - stream: the stream.
//   - samples: the samples.
//   - open: the server whose page is open, or "".
//   - preferences: the caller's preferences.
//
// Returns:
//   - error: a failure to render or send.
func (s *Stream) follow(
	ctx context.Context, stream *sse.Stream, samples <-chan live.Sample, open string, preferences users.Preferences,
) error {
	for {
		select {
		case sample, more := <-samples:
			if !more {
				return nil
			}

			update, err := s.liveUpdate(ctx, &sample, open, preferences)
			if err != nil {
				return err
			}

			err = stream.Event(sse.Event{Name: "", Data: update, ID: "", Retry: 0})
			if err != nil {
				return err
			}
		case <-stream.Done():
			return nil
		}
	}
}

// handler returns the handler of the pages' live stream: for each new
// sample, the fragments of the page it changes. ?server= names the server
// whose page is open, whose tiles it also sends.
//
// Returns:
//   - fiber.Handler: the handler.
func (s *Stream) handler() fiber.Handler {
	return sse.New(sse.Config{Retry: liveRetry, Handler: func(c fiber.Ctx, stream *sse.Stream) error {
		caller := authz.CallerOf(c)

		preferences, err := s.deps.Frame.Preferences(c.Context(), caller.User.Subject)
		if err != nil {
			return err
		}

		samples, unsubscribe, ok := s.deps.Live.Subscribe(caller.User.Subject)
		if !ok {
			return nil
		}

		defer unsubscribe()

		return s.follow(c.Context(), stream, samples, c.Query("server"), preferences)
	}})
}

// liveUpdate renders what a sample changes on a page. That is its server's
// sidebar entry and fan control, and the time the page's readings are from.
// The server's tiles are included when its page is open.
//
// Parameters:
//   - ctx: cancellation.
//   - sample: the sample.
//   - open: the server whose page is open, or "".
//   - preferences: the caller's preferences.
//
// Returns:
//   - string: the fragments.
//   - error: a failure to render them.
func (s *Stream) liveUpdate(
	ctx context.Context, sample *live.Sample, open string, preferences users.Preferences,
) (string, error) {
	fans := s.deps.Frame.Control(sample.Server)
	update := layout.LiveUpdate{
		Nav: fans.Nav(sample.Server), Control: fans.View(sample.Server), Server: sample.Server,
		AsOf: frame.AsOf(sample.Time, &preferences), Tiles: nil,
	}

	if config, ok := s.deps.Configs[sample.Server]; ok && sample.Server == open {
		update.Tiles = server.Tiles(&config, sample, &preferences)
	}

	var html strings.Builder

	err := layout.Live(update).Render(ctx, &html)
	if err != nil {
		return "", fmt.Errorf("render live update: %w", err)
	}

	return html.String(), nil
}
