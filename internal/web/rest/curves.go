// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// Curves reads and changes which curve each server runs.
type Curves interface {
	// Get returns a server's curve and its history.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server's name.
	//
	// Returns:
	//   - revisions.View: the curve and its history.
	//   - error: [revisions.ErrUnknownServer], or a failed query.
	Get(ctx context.Context, server string) (revisions.View, error)

	// Learn lets gpsu propose revisions from a server's readings.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: [revisions.ErrForbidden], [revisions.ErrUnknownServer], or a
	//     failed statement.
	Learn(ctx context.Context, actor revisions.Actor, server string) error

	// Pin keeps a server's curve as it is.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: [revisions.ErrForbidden], [revisions.ErrUnknownServer], or a
	//     failed statement.
	Pin(ctx context.Context, actor revisions.Actor, server string) error

	// Rollback runs an earlier revision or the configured curve.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - server: the server's name.
	//   - revisionID: the revision, or 0 for the configured curve.
	//
	// Returns:
	//   - error: [revisions.ErrForbidden], [revisions.ErrUnknownServer],
	//     [revisions.ErrNotFound], [revisions.ErrInvalid], or a failed statement.
	Rollback(ctx context.Context, actor revisions.Actor, server string, revisionID int64) error

	// Save stores a new revision and runs it.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - server: the server's name.
	//   - replacement: the curve.
	//   - reason: why it changes.
	//
	// Returns:
	//   - store.Revision: the revision.
	//   - error: [revisions.ErrForbidden], [revisions.ErrUnknownServer],
	//     [revisions.ErrInvalid], or a failed statement.
	Save(
		ctx context.Context, actor revisions.Actor, server string, replacement curve.Curve, reason string,
	) (store.Revision, error)

	// Unpin lets learning propose revisions again.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: [revisions.ErrForbidden], [revisions.ErrUnknownServer], or a
	//     failed statement.
	Unpin(ctx context.Context, actor revisions.Actor, server string) error

	// Unlearn stops gpsu from proposing revisions for a server.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: [revisions.ErrForbidden], [revisions.ErrUnknownServer], or a
	//     failed statement.
	Unlearn(ctx context.Context, actor revisions.Actor, server string) error
}

// CurveView is a server's curve and its history as
// /api/v1/servers/{name}/curve shows it.
type CurveView struct {
	// Active is the curve the server runs.
	Active curve.Curve `json:"active"`

	// Configured is the curve in the configuration file.
	Configured curve.Curve `json:"configured"`

	// Revisions are the newest revisions from newest to oldest.
	Revisions []CurveRevision `json:"revisions"`
	// State is which revision runs and how the curve may change.
	State CurveState `json:"state"`
}

// CurveState is which revision a server runs and how its curve may change.
type CurveState struct {
	// Updated is when it last changed, or null for never.
	Updated *time.Time `json:"updated"`

	// UpdatedBy is who last changed it, or "".
	UpdatedBy string `json:"updatedBy"`

	// RevisionID is the revision the server runs, or 0 for the configured
	// curve.
	RevisionID int64 `json:"revisionId"`

	// Pinned keeps the curve as it is.
	Pinned bool `json:"pinned"`

	// Learning lets gpsu propose revisions.
	Learning bool `json:"learning"`
}

// CurveRevision is one revision of a server's curve.
type CurveRevision struct {
	// Created is when it was made.
	Created time.Time `json:"created"`

	// Author is who made it, or gpsu for a learned one.
	Author string `json:"author"`

	// Reason says why it was made.
	Reason string `json:"reason"`

	// Curve is the curve.
	Curve curve.Curve `json:"curve"`

	// ID identifies it.
	ID int64 `json:"id"`
}

// CurveSave is the body of a request to save a new revision.
type CurveSave struct {
	// Reason says why the curve changes.
	Reason string `json:"reason"`

	// Curve is the new curve.
	Curve curve.Curve `json:"curve"`
}

// CurveRollback is the body of a request to run an earlier revision.
type CurveRollback struct {
	// Revision is the revision, or 0 for the configured curve.
	Revision int64 `json:"revision"`
}

// errBadCurve is a curve request that cannot be read.
var errBadCurve = fiber.NewError(fiber.StatusBadRequest,
	`the body must be {"curve": [{"temp": 55, "percent": 10}, ...], "reason": "why"}, or {"revision": 12}`)

// curveOf serves a server's curve and its history.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for an unknown server, a failed query, or a failure to
//     write.
func (s *API) curveOf(c fiber.Ctx) error {
	view, err := s.deps.Curves.Get(c.Context(), c.Params("name"))
	if err != nil {
		return curveError(err)
	}

	return c.JSON(curveView(&view))
}

// learnCurve lets gpsu propose revisions for a server.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404, or a failed statement.
func (s *API) learnCurve(c fiber.Ctx) error {
	err := s.deps.Curves.Learn(c.Context(), curveActor(c), c.Params("name"))
	if err != nil {
		return curveError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// pinCurve pins a server's curve.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404, or a failed statement.
func (s *API) pinCurve(c fiber.Ctx) error {
	err := s.deps.Curves.Pin(c.Context(), curveActor(c), c.Params("name"))
	if err != nil {
		return curveError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// rollbackCurve runs an earlier revision of a server's curve.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400, 403, or 404, or a failed statement.
func (s *API) rollbackCurve(c fiber.Ctx) error {
	var request CurveRollback

	err := decodeStrict(c.Body(), &request)
	if err != nil || request.Revision < 0 {
		return errBadCurve
	}

	err = s.deps.Curves.Rollback(c.Context(), curveActor(c), c.Params("name"), request.Revision)
	if err != nil {
		return curveError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// saveCurve stores a new revision of a server's curve and runs it.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400, 403, or 404, or a failed statement.
func (s *API) saveCurve(c fiber.Ctx) error {
	var request CurveSave

	err := decodeStrict(c.Body(), &request)
	if err != nil || len(request.Curve) == 0 {
		return errBadCurve
	}

	revision, err := s.deps.Curves.Save(c.Context(), curveActor(c), c.Params("name"), request.Curve, request.Reason)
	if err != nil {
		return curveError(err)
	}

	return c.Status(fiber.StatusCreated).JSON(revisionOf(&revision))
}

// unlearnCurve stops gpsu from proposing revisions for a server.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404, or a failed statement.
func (s *API) unlearnCurve(c fiber.Ctx) error {
	err := s.deps.Curves.Unlearn(c.Context(), curveActor(c), c.Params("name"))
	if err != nil {
		return curveError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// unpinCurve unpins a server's curve.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404, or a failed statement.
func (s *API) unpinCurve(c fiber.Ctx) error {
	err := s.deps.Curves.Unpin(c.Context(), curveActor(c), c.Params("name"))
	if err != nil {
		return curveError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// curveActor returns the request's user as the curves see them.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - revisions.Actor: the user.
func curveActor(c fiber.Ctx) revisions.Actor {
	caller := authz.CallerOf(c)

	return revisions.Actor{Subject: caller.User.Subject, Role: caller.User.Role}
}

// curveError maps a curve failure to its response. A curve the server
// cannot run says why.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - error: a 400, 403, or 404, or the failure itself.
func curveError(err error) error {
	switch {
	case errors.Is(err, revisions.ErrUnknownServer):
		return errUnknownServer
	case errors.Is(err, revisions.ErrNotFound):
		return fiber.NewError(fiber.StatusNotFound, "no such revision")
	case errors.Is(err, revisions.ErrForbidden):
		return authz.ErrForbidden
	case errors.Is(err, revisions.ErrInvalid):
		return fiber.NewError(fiber.StatusBadRequest, messageOf(err))
	default:
		return fmt.Errorf("curve: %w", err)
	}
}

// curveView converts a server's curve and its history.
//
// Parameters:
//   - view: the curve and its history.
//
// Returns:
//   - CurveView: the response.
func curveView(view *revisions.View) CurveView {
	state := CurveState{
		Updated: nil, UpdatedBy: view.State.UpdatedBy, RevisionID: view.State.RevisionID,
		Pinned: view.State.Pinned, Learning: view.State.Learning,
	}
	if !view.State.Updated.IsZero() {
		state.Updated = &view.State.Updated
	}

	body := CurveView{
		State: state, Active: view.Active, Configured: view.Configured,
		Revisions: make([]CurveRevision, 0, len(view.Revisions)),
	}

	for i := range view.Revisions {
		body.Revisions = append(body.Revisions, revisionOf(&view.Revisions[i]))
	}

	return body
}

// revisionOf converts a revision.
//
// Parameters:
//   - revision: the revision.
//
// Returns:
//   - CurveRevision: the response.
func revisionOf(revision *store.Revision) CurveRevision {
	return CurveRevision{
		Created: revision.Created, Author: revision.Author, Reason: revision.Reason, Curve: revision.Curve,
		ID: revision.ID,
	}
}
