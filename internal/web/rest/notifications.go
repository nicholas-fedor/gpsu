// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// Notifications keeps the notification targets.
type Notifications interface {
	// Create adds a target.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - draft: the target.
	//
	// Returns:
	//   - notify.View: the target.
	//   - error: [notify.ErrReadOnly], [notify.ErrInvalid], or a failed
	//     statement.
	Create(ctx context.Context, actor string, draft *notify.Draft) (notify.View, error)

	// Delete removes a target.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - id: the target.
	//
	// Returns:
	//   - error: [notify.ErrReadOnly], [notify.ErrNotFound],
	//     [notify.ErrInvalid], or a failed statement.
	Delete(ctx context.Context, actor, id string) error

	// Editable reports whether targets may be added and changed.
	//
	// Returns:
	//   - bool: true with a notifications key.
	Editable() bool

	// History returns the notifications sent before a time from newest to
	// oldest.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - before: the time to page back from. The zero time means now.
	//   - limit: the most notifications to return.
	//
	// Returns:
	//   - []notify.Record: the notifications.
	//   - error: a failed query.
	History(ctx context.Context, before time.Time, limit int) ([]notify.Record, error)

	// List returns every target.
	//
	// Returns:
	//   - []notify.View: the targets.
	List() []notify.View

	// Test sends a test to a target.
	//
	// Parameters:
	//   - ctx: cancellation and deadline.
	//   - actor: the admin.
	//   - id: the target.
	//
	// Returns:
	//   - error: [notify.ErrNotFound], [notify.ErrTooSoon],
	//     [notify.ErrInvalid], or the send's failure.
	Test(ctx context.Context, actor, id string) error

	// Update changes a target.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - id: the target.
	//   - draft: the change. An empty URL keeps the target's URL.
	//
	// Returns:
	//   - notify.View: the target.
	//   - error: [notify.ErrReadOnly], [notify.ErrNotFound],
	//     [notify.ErrInvalid], or a failed statement.
	Update(ctx context.Context, actor, id string, draft *notify.Draft) (notify.View, error)
}

// targetList is the notification targets and whether they can change.
type targetList struct {
	// Targets are the targets.
	Targets []targetJSON `json:"targets"`

	// Editable reports whether targets may be added and changed.
	Editable bool `json:"editable"`
}

// targetJSON is a target as the API shows it. It never holds the URL.
type targetJSON struct {
	// Updated is when it last changed, or null for one from the
	// configuration file.
	Updated *time.Time `json:"updated"`

	// ID identifies it.
	ID string `json:"id"`

	// Name names it.
	Name string `json:"name"`

	// Display is its URL without credentials.
	Display string `json:"display"`

	// MinSeverity is the least urgent event it receives.
	MinSeverity string `json:"minSeverity"`

	// UpdatedBy is who last changed it.
	UpdatedBy string `json:"updatedBy"`

	// Enabled lets it receive events.
	Enabled bool `json:"enabled"`

	// FromConfig marks a target from the configuration file.
	FromConfig bool `json:"fromConfig"`

	// NeedsURL marks a target whose URL must be entered again.
	NeedsURL bool `json:"needsURL"` //nolint:tagliatelle // "URL" is an initialism.
}

// targetDraft is a target as an admin sends it.
type targetDraft struct {
	// Name names it.
	Name string `json:"name"`

	// URL is its shoutrrr URL, or "" to keep the URL it has.
	URL string `json:"url"`

	// MinSeverity is "info", "warning", or "critical".
	MinSeverity string `json:"minSeverity"`

	// Enabled lets it receive events.
	Enabled bool `json:"enabled"`
}

// historyPage is a page of the notification history.
type historyPage struct {
	// Older is the time to page back from for older notifications, or null
	// on the last page.
	Older *time.Time `json:"older"`

	// Notifications are the notifications from newest to oldest.
	Notifications []notificationJSON `json:"notifications"`
}

// notificationJSON is one notification as the API shows it.
type notificationJSON struct {
	// Time is when it happened.
	Time time.Time `json:"time"`

	// ID identifies it.
	ID string `json:"id"`

	// Server is the server it concerns, or "" for gpsu itself.
	Server string `json:"server"`

	// Severity is how urgent it was.
	Severity string `json:"severity"`

	// Title is its summary.
	Title string `json:"title"`

	// Deliveries are what became of it at each target.
	Deliveries []notify.Delivery `json:"deliveries"`
}

// History page sizes.
const (
	// historyPageSize is a page's size when the request names none.
	historyPageSize = 20

	// maxHistoryPage is the largest page a request may ask for.
	maxHistoryPage = 100
)

// createTarget adds a target from the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: as [notificationError] maps it.
func (s *API) createTarget(c fiber.Ctx) error {
	draft, err := draftOf(c)
	if err != nil {
		return err
	}

	view, err := s.deps.Notifications.Create(c.Context(), authz.CallerOf(c).User.Subject, &draft)
	if err != nil {
		return notificationError(err)
	}

	return c.Status(fiber.StatusCreated).JSON(jsonOf(&view))
}

// deleteTarget removes a target.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: as [notificationError] maps it.
func (s *API) deleteTarget(c fiber.Ctx) error {
	err := s.deps.Notifications.Delete(c.Context(), authz.CallerOf(c).User.Subject, c.Params("id"))
	if err != nil {
		return notificationError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// notificationHistory serves a page of the notification history. ?before=
// pages back from a time. ?limit= sets the page's size.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 for a time or size that does not parse, or a failed query.
func (s *API) notificationHistory(c fiber.Ctx) error {
	var before time.Time

	if raw := c.Query("before"); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return fiber.NewError(fiber.StatusBadRequest, "before must be an RFC 3339 time")
		}

		before = parsed
	}

	limit := fiber.Query(c, "limit", historyPageSize)
	if limit < 1 || limit > maxHistoryPage {
		return fiber.NewError(fiber.StatusBadRequest, "limit must be from 1 to 100")
	}

	records, err := s.deps.Notifications.History(c.Context(), before, limit)
	if err != nil {
		return fmt.Errorf("notification history: %w", err)
	}

	page := historyPage{Older: nil, Notifications: make([]notificationJSON, 0, len(records))}

	for _, record := range records {
		page.Notifications = append(page.Notifications, notificationJSON{
			Time: record.Time, ID: record.ID, Server: record.Server, Severity: record.Severity.String(),
			Title: record.Title, Deliveries: record.Deliveries,
		})
	}

	if len(records) == limit {
		page.Older = &records[len(records)-1].Time
	}

	return c.JSON(page)
}

// listTargets serves every target and whether they can change.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed write.
func (s *API) listTargets(c fiber.Ctx) error {
	views := s.deps.Notifications.List()
	list := targetList{Targets: make([]targetJSON, 0, len(views)), Editable: s.deps.Notifications.Editable()}

	for i := range views {
		list.Targets = append(list.Targets, jsonOf(&views[i]))
	}

	return c.JSON(list)
}

// testTarget sends a test to a target.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: as [notificationError] maps it, or a 502 for a send that
//     failed.
func (s *API) testTarget(c fiber.Ctx) error {
	err := s.deps.Notifications.Test(c.Context(), authz.CallerOf(c).User.Subject, c.Params("id"))

	switch {
	case err == nil:
		return c.SendStatus(fiber.StatusNoContent)
	case errors.Is(err, notify.ErrNotFound), errors.Is(err, notify.ErrTooSoon), errors.Is(err, notify.ErrInvalid):
		return notificationError(err)
	default:
		return fiber.NewError(fiber.StatusBadGateway, "the target refused the test: "+err.Error())
	}
}

// updateTarget changes a target from the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: as [notificationError] maps it.
func (s *API) updateTarget(c fiber.Ctx) error {
	draft, err := draftOf(c)
	if err != nil {
		return err
	}

	view, err := s.deps.Notifications.Update(c.Context(), authz.CallerOf(c).User.Subject, c.Params("id"), &draft)
	if err != nil {
		return notificationError(err)
	}

	return c.JSON(jsonOf(&view))
}

// registerNotifications installs the notification routes for admins.
// Changes need a browser sign-in. Without a notifications block, gpsu has no
// such routes.
//
// Parameters:
//   - v1: the group the routes go under.
func (s *API) registerNotifications(v1 fiber.Router) {
	if s.deps.Notifications == nil {
		return
	}

	admin, interactive := authz.RequireRole(auth.RoleAdmin), authz.RequireInteractive
	v1.Get("/notifications", admin, s.listTargets)
	v1.Get("/notifications/history", admin, s.notificationHistory)
	v1.Post("/notifications", admin, interactive, s.createTarget)
	v1.Patch("/notifications/:id", admin, interactive, s.updateTarget)
	v1.Delete("/notifications/:id", admin, interactive, s.deleteTarget)
	v1.Post("/notifications/:id/test", admin, interactive, s.testTarget)
}

// draftOf reads a target from the request body. The URL becomes a secret at
// once.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - notify.Draft: the target.
//   - error: a 400 for a body that is not a target, or an unknown severity.
func draftOf(c fiber.Ctx) (notify.Draft, error) {
	var body targetDraft

	err := decodeStrict(c.Body(), &body)
	if err != nil {
		return notify.Draft{}, fiber.NewError(fiber.StatusBadRequest, "the body must be a notification target")
	}

	severity, err := notify.ParseSeverity(body.MinSeverity)
	if err != nil {
		return notify.Draft{}, fiber.NewError(fiber.StatusBadRequest, err.Error())
	}

	return notify.Draft{
		URL: secret.Secret(body.URL), Name: body.Name, MinSeverity: severity, Enabled: body.Enabled,
	}, nil
}

// jsonOf returns a target as the API shows it.
//
// Parameters:
//   - view: the target.
//
// Returns:
//   - targetJSON: the target.
func jsonOf(view *notify.View) targetJSON {
	shown := targetJSON{
		Updated: nil, ID: view.ID, Name: view.Name, Display: view.Display, MinSeverity: view.MinSeverity.String(),
		UpdatedBy: view.UpdatedBy, Enabled: view.Enabled, FromConfig: view.FromConfig, NeedsURL: view.NeedsURL,
	}

	if !view.Updated.IsZero() {
		shown.Updated = &view.Updated
	}

	return shown
}

// notificationError maps a target change's failure to a response.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - error: a 409 without a key, a 404 for no such target, a 400 for an
//     invalid change, a 429 for a test sent too soon, or err otherwise.
func notificationError(err error) error {
	switch {
	case errors.Is(err, notify.ErrReadOnly):
		return fiber.NewError(fiber.StatusConflict, err.Error())
	case errors.Is(err, notify.ErrNotFound):
		return fiber.NewError(fiber.StatusNotFound, err.Error())
	case errors.Is(err, notify.ErrInvalid):
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	case errors.Is(err, notify.ErrTooSoon):
		return fiber.NewError(fiber.StatusTooManyRequests, err.Error())
	default:
		return fmt.Errorf("notifications: %w", err)
	}
}
