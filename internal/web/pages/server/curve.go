// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
	serverUI "github.com/nicholas-fedor/gpsu/internal/web/ui/server"
)

// curveDate formats a revision's date.
const curveDate = "2006-01-02 15:04"

// curvePrefixes are the prefixes a refused curve's error carries. The page
// leaves them out. Longer ones come first.
var curvePrefixes = []string{
	"revisions: invalid curve: ", "control: invalid curve: ", "curve: invalid: ", "curve: ", "control: ",
}

// curveCard builds the curve a server runs and its revisions.
//
// Parameters:
//   - ctx: cancellation.
//   - view: the page.
//   - config: the server's configuration.
//   - latest: the server's latest sample, or nil.
//
// Returns:
//   - *serverUI.CurveCard: the card.
//   - error: a failed query.
func (s *Page) curveCard(
	ctx context.Context, view *frame.Page, config *control.Config, latest *live.Sample,
) (*serverUI.CurveCard, error) {
	running, err := s.deps.Curves.Get(ctx, config.Name)
	if err != nil {
		return nil, fmt.Errorf("read the curve: %w", err)
	}

	degrees, convert := view.Preferences.Degrees()
	card := &serverUI.CurveCard{
		Chart: curveOf(config, &running, latest, degrees, convert), Running: "Current curve: template",
		Revisions: make([]serverUI.Revision, 0, len(running.Revisions)), Pinned: running.State.Pinned,
		Learning:   running.State.Learning,
		Configured: running.State.RevisionID == 0, CanChange: view.Caller.User.Role.Allows(auth.RoleAdmin),
	}

	if !card.Configured {
		card.Running = "Current curve: revision " + strconv.FormatInt(running.State.RevisionID, 10)
	}

	location := view.Preferences.Location()

	for _, revision := range running.Revisions {
		card.Revisions = append(card.Revisions, serverUI.Revision{
			ID: strconv.FormatInt(revision.ID, 10), Date: revision.Created.In(location).Format(curveDate),
			Reason: revision.Reason, Author: revision.Author, Running: revision.ID == running.State.RevisionID,
		})
	}

	return card, nil
}

// learnCurve turns learning on for a server. It then shows the server again.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404, or a failed statement.
func (s *Page) learnCurve(c fiber.Ctx) error {
	return s.changeCurve(c, func(actor revisions.Actor, name string) error {
		return s.deps.Curves.Learn(c.Context(), actor, name)
	})
}

// pinCurve pins a server's curve. It then shows the server again.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404, or a failed statement.
func (s *Page) pinCurve(c fiber.Ctx) error {
	return s.changeCurve(c, func(actor revisions.Actor, name string) error {
		return s.deps.Curves.Pin(c.Context(), actor, name)
	})
}

// rollbackCurve runs an earlier revision of a server's curve. It then shows the
// server again.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400, 403, or 404, or a failed statement.
func (s *Page) rollbackCurve(c fiber.Ctx) error {
	revision, err := strconv.ParseInt(c.FormValue("revision"), 10, 64)
	if err != nil || revision < 0 {
		return fiber.ErrBadRequest
	}

	return s.changeCurve(c, func(actor revisions.Actor, name string) error {
		return s.deps.Curves.Rollback(c.Context(), actor, name, revision)
	})
}

// unlearnCurve turns learning off for a server. It then shows the server again.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404, or a failed statement.
func (s *Page) unlearnCurve(c fiber.Ctx) error {
	return s.changeCurve(c, func(actor revisions.Actor, name string) error {
		return s.deps.Curves.Unlearn(c.Context(), actor, name)
	})
}

// unpinCurve unpins a server's curve. It then shows the server again.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404, or a failed statement.
func (s *Page) unpinCurve(c fiber.Ctx) error {
	return s.changeCurve(c, func(actor revisions.Actor, name string) error {
		return s.deps.Curves.Unpin(c.Context(), actor, name)
	})
}

// changeCurve makes a change to a server's curve. It then shows the server
// again. A curve the server cannot run is explained on the page.
//
// Parameters:
//   - c: the request.
//   - change: makes the change.
//
// Returns:
//   - error: a 403 or 404, or a failed statement.
func (s *Page) changeCurve(c fiber.Ctx, change func(actor revisions.Actor, name string) error) error {
	name := c.Params("name")
	if _, ok := s.deps.Configs.Config(name); !ok {
		return fiber.ErrNotFound
	}

	caller := authz.CallerOf(c)

	err := change(revisions.Actor{Subject: caller.User.Subject, Role: caller.User.Role}, name)

	switch {
	case err == nil:
		return c.Redirect().Status(fiber.StatusSeeOther).To("/servers/" + name)
	case errors.Is(err, revisions.ErrForbidden):
		return authz.ErrForbidden
	case errors.Is(err, revisions.ErrNotFound), errors.Is(err, revisions.ErrUnknownServer):
		return fiber.ErrNotFound
	case errors.Is(err, revisions.ErrInvalid):
		return s.curveError(c, err)
	default:
		return fmt.Errorf("change the curve: %w", err)
	}
}

// curveError shows a server with why its curve did not change.
//
// Parameters:
//   - c: the request.
//   - cause: why the curve did not change.
//
// Returns:
//   - error: a failed query.
func (s *Page) curveError(c fiber.Ctx, cause error) error {
	view, server, err := s.serverView(c)
	if err != nil {
		return err
	}

	server.Error = "Curve not changed. " + curveReason(cause)

	c.Status(fiber.StatusBadRequest)

	return frame.Render(c, view.Shell, serverUI.Page(server))
}

// curveOf returns the curve a server runs with its operating point. When a
// revision runs, the configured curve is drawn beneath it.
//
// Parameters:
//   - config: the server's configuration.
//   - running: the curve it runs and its history.
//   - latest: its latest sample, or nil.
//   - degrees: the temperature unit's symbol.
//   - convert: converts a Celsius temperature to that unit.
//
// Returns:
//   - *chart.Curve: the curve.
func curveOf(
	config *control.Config, running *revisions.View, latest *live.Sample, degrees string,
	convert func(float64) float64,
) *chart.Curve {
	drawn := &chart.Curve{
		Now: nil, Unit: degrees, Points: points(running.Active, convert), Configured: nil,
		Handoff: convert(config.Policy.HandoffControlTemp), MinPercent: config.Limits.MinPercent,
		Width: curveWidth, Height: curveHeight, ID: "curve", Label: "Current", ConfiguredLabel: "Template",
	}

	if running.State.RevisionID != 0 {
		drawn.Configured = points(running.Configured, convert)
	}

	if latest != nil && latest.ControlTemp != nil && latest.PolicyPercent != nil {
		drawn.Now = &chart.CurvePoint{Temp: convert(*latest.ControlTemp), Percent: *latest.PolicyPercent}
	}

	return drawn
}

// points converts a curve's points for the chart.
//
// Parameters:
//   - source: the curve.
//   - convert: converts a Celsius temperature to the chart's unit.
//
// Returns:
//   - []chart.CurvePoint: the points.
func points(source curve.Curve, convert func(float64) float64) []chart.CurvePoint {
	converted := make([]chart.CurvePoint, 0, len(source))
	for _, point := range source {
		converted = append(converted, chart.CurvePoint{Temp: convert(point.Temp), Percent: point.Percent})
	}

	return converted
}

// curveReason says why a curve was refused in a sentence for the page.
//
// Parameters:
//   - err: the refusal.
//
// Returns:
//   - string: the reason without its package prefixes.
func curveReason(err error) string {
	reason := err.Error()

	for trimmed := true; trimmed; {
		trimmed = false

		for _, prefix := range curvePrefixes {
			if rest, cut := strings.CutPrefix(reason, prefix); cut {
				reason, trimmed = rest, true
			}
		}
	}

	return strings.ToUpper(reason[:1]) + reason[1:] + "."
}
