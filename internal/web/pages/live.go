// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package pages

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/sse"

	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// asOfLayout formats when a page's readings are from.
const asOfLayout = time.TimeOnly

// liveRetry is how long a browser waits before following the stream again.
const liveRetry = 3 * time.Second

// liveStream returns the handler of the pages' live stream: for each new
// sample, the fragments of the page it changes. ?server= names the server
// whose page is open, whose tiles it also sends.
//
// Returns:
//   - fiber.Handler: the handler.
func (s *Pages) liveStream() fiber.Handler {
	return sse.New(sse.Config{Retry: liveRetry, Handler: func(c fiber.Ctx, stream *sse.Stream) error {
		caller := authz.CallerOf(c)

		preferences, err := s.deps.Users.Preferences(c.Context(), caller.User.Subject)
		if err != nil {
			return fmt.Errorf("read preferences: %w", err)
		}

		samples, unsubscribe, ok := s.deps.Live.Subscribe(caller.User.Subject)
		if !ok {
			return nil
		}

		defer unsubscribe()

		return s.follow(c.Context(), stream, samples, c.Query("server"), preferences)
	}})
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
func (s *Pages) follow(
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
func (s *Pages) liveUpdate(
	ctx context.Context, sample *live.Sample, open string, preferences users.Preferences,
) (string, error) {
	state := s.controlOf(sample.Server)
	location := locationOf(preferences)
	update := layout.LiveUpdate{
		Nav:     layout.NavServer{Name: sample.Server, Status: state.short, Tone: state.tone},
		Control: ui.ControlView{Server: sample.Server, Label: state.label, Detail: state.detail, Tone: state.tone},
		Server:  sample.Server, AsOf: "As of " + sample.Time.In(location).Format(asOfLayout), Tiles: nil,
	}

	if config, ok := s.deps.Configs[sample.Server]; ok && sample.Server == open {
		degrees, convert := temperatureUnit(preferences)

		update.Tiles = tilesOf(&config, sample, degrees, convert)
	}

	var html strings.Builder

	err := layout.Live(update).Render(ctx, &html)
	if err != nil {
		return "", fmt.Errorf("render live update: %w", err)
	}

	return html.String(), nil
}
