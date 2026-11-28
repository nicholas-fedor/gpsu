// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
	overviewUI "github.com/nicholas-fedor/gpsu/internal/web/ui/overview"
)

// newName is a new dashboard's name until its owner renames it.
const newName = "My dashboard"

// newDraftID stands for a dashboard not saved yet in the editor's paths. No
// stored dashboard has it. Stored IDs are uppercase.
const newDraftID = "new"

// Widget sizes of a new widget.
const (
	// newWidth is its width. It spans half the row.
	newWidth = dashboards.WidthHalf

	// newHeight is its height.
	newHeight = dashboards.HeightMedium
)

// confirmDelete asks drawEdit to confirm deleting the dashboard rather than
// explain an error.
const confirmDelete = "\x00delete"

// errBadDraft refuses a draft the form did not send intact.
var errBadDraft = browser.Refuse(fiber.StatusBadRequest, "the dashboard being edited was not sent intact",
	layout.NoticePage{
		Title:   "Your changes didn't arrive intact",
		Message: "gpsu didn't save the dashboard. Reload it and make the changes again.",
		Link:    "", LinkLabel: "Reload the dashboard",
	})

// create opens a new dashboard for editing. Nothing is stored until it is
// saved. Leaving the editor then leaves no dashboard behind.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 for a role that may not build dashboards, or a failure to
//     redirect.
func (s *Page) create(c fiber.Ctx) error {
	if !authz.CallerOf(c).Access.Can(access.BuildDashboards) {
		return fiber.ErrForbidden
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To(editHref(newDraftID))
}

// drawEdit writes a dashboard being edited.
//
// Parameters:
//   - c: the request.
//   - id: the dashboard.
//   - draft: the dashboard being edited.
//   - editor: the widget being edited, or nil.
//   - problem: why the draft was not saved, or "".
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) drawEdit(
	c fiber.Ctx, id string, draft *dashboards.Draft, editor *overviewUI.Editor, problem string,
) error {
	view, err := s.deps.Frame.Page(c, "Edit "+draft.Name, "overview")
	if err != nil {
		return err
	}

	encoded, _ := json.Marshal(draft)

	page := overviewUI.Edit{
		Editor: editor, Action: editHref(id), Cancel: "/dashboards/" + id, Draft: string(encoded), Name: draft.Name,
		Error: problem, CSRFToken: view.Shell.CSRFToken, Cards: s.cards(c.Context(), &view, draft),
		Shared: draft.Shared, CanShare: view.Caller.Access.Can(access.ShareDashboards), ConfirmDelete: false,
		New: id == newDraftID,
	}

	if page.New {
		page.Cancel = "/"
	}

	switch problem {
	case "":
	case confirmDelete:
		page.Error, page.ConfirmDelete = "", true
	default:
		c.Status(fiber.StatusBadRequest)
	}

	return frame.Render(c, view.Shell, overviewUI.EditPage(page))
}

// edit opens a dashboard for editing.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a dashboard the caller cannot see, a 403 for one they
//     may not change, or a failed query.
func (s *Page) edit(c fiber.Ctx) error {
	stored, err := s.editable(c)
	if err != nil {
		return err
	}

	if stored.ID == newDraftID {
		stored, err = s.newDraft(c)
		if err != nil {
			return err
		}
	}

	return s.drawEdit(c, stored.ID, &dashboards.Draft{
		Name: stored.Name, Layout: stored.Layout, Shared: stored.Shared,
	}, nil, "")
}

// newDraft starts a new dashboard. It copies the dashboard the request names
// in from. Without one, it starts from the built-in layout.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - dashboards.Dashboard: the draft.
//   - error: a 404 for a dashboard to copy the caller cannot see, or a failed
//     query.
func (s *Page) newDraft(c fiber.Ctx) (dashboards.Dashboard, error) {
	draft := dashboards.Dashboard{
		Created: time.Time{}, Updated: time.Time{}, ID: newDraftID, Owner: "", Name: newName,
		Layout: dashboards.Default(s.deps.Servers()), Shared: false, Editable: true,
	}

	from := c.Query("from")
	if from == "" {
		return draft, nil
	}

	source, err := s.deps.Dashboards.Get(c.Context(), boardCaller(c), from)
	if err != nil {
		return dashboards.Dashboard{}, boardError(err)
	}

	draft.Name, draft.Layout = dashboards.CopyName(source.Name), source.Layout

	return draft, nil
}

// editable returns the dashboard a request names when the caller may change it.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - dashboards.Dashboard: the dashboard.
//   - error: a 404 for a dashboard the caller cannot see, a 403 for one they
//     may not change, or a failed query.
func (s *Page) editable(c fiber.Ctx) (dashboards.Dashboard, error) {
	if c.Params("id") == newDraftID {
		if !authz.CallerOf(c).Access.Can(access.BuildDashboards) {
			return dashboards.Dashboard{}, fiber.ErrForbidden
		}

		return dashboards.Dashboard{
			Created: time.Time{}, Updated: time.Time{}, ID: newDraftID, Owner: "", Name: "",
			Layout: dashboards.Layout{Widgets: nil}, Shared: false, Editable: true,
		}, nil
	}

	stored, err := s.deps.Dashboards.Get(c.Context(), boardCaller(c), c.Params("id"))
	if err != nil {
		return dashboards.Dashboard{}, boardError(err)
	}

	if !stored.Editable || dashboards.BuiltIn(stored.ID) {
		return dashboards.Dashboard{}, fiber.ErrForbidden
	}

	return stored, nil
}

// cards draws the draft's widgets with their controls.
//
// Parameters:
//   - ctx: cancellation.
//   - view: the page.
//   - draft: the dashboard being edited.
//
// Returns:
//   - []overviewUI.Card: the cards.
func (s *Page) cards(ctx context.Context, view *frame.Page, draft *dashboards.Draft) []overviewUI.Card {
	builder := widgets.NewBuilder(s.deps.Widgets, view.Caller.Access, &view.Preferences, s.now())
	cards := make([]overviewUI.Card, 0, len(draft.Layout.Widgets))

	for i := range draft.Layout.Widgets {
		widget := &draft.Layout.Widgets[i]

		drawn, visible, err := builder.Build(ctx, widget)

		switch {
		case err != nil:
			drawn.Empty = "This widget couldn't load. Reload the page to try again."
		case !visible:
			drawn.Empty = "Your role can't view this widget's data."
		default:
		}

		drawn.Title = titleOf(widget, drawn.Title)
		cards = append(cards, overviewUI.Card{
			Widget: drawn, Width: strconv.Itoa(widget.Width), Height: string(widget.Height), First: i == 0,
			Last: i == len(draft.Layout.Widgets)-1,
		})
	}

	return cards
}

// step applies one step to the draft a form sends. Saving stores it. Every
// other step draws it again.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 for a draft not sent intact, a 403 or a 404 for a
//     dashboard the caller may not change, a failed statement, or a failure
//     to write.
func (s *Page) step(c fiber.Ctx) error {
	stored, err := s.editable(c)
	if err != nil {
		return err
	}

	var draft dashboards.Draft

	err = json.Unmarshal([]byte(c.FormValue("draft")), &draft)
	if err != nil {
		return errBadDraft
	}

	overlay(c, &draft)

	op, target, _ := strings.Cut(c.FormValue("op"), ":")

	switch op {
	case "save":
		return s.save(c, stored.ID, &draft)
	case "reset":
		draft.Layout = dashboards.Default(s.deps.Servers())
	case "left", "right", "remove":
		draft.Layout.Widgets = arrange(draft.Layout.Widgets, op, target)
	case "add", "edit", "pick", "apply":
		return s.editorStep(c, stored.ID, &draft, op, target)
	case "delete":
		return s.drawEdit(c, stored.ID, &draft, nil, confirmDelete)
	case "delete-confirm":
		return s.remove(c, stored.ID)
	default:
	}

	return s.drawEdit(c, stored.ID, &draft, nil, "")
}

// remove deletes the dashboard and returns to the Overview. A new
// dashboard was never stored and only returns.
//
// Parameters:
//   - c: the request.
//   - id: the dashboard.
//
// Returns:
//   - error: a 403 or a 404 for a dashboard the caller may not delete, or a
//     failed statement.
func (s *Page) remove(c fiber.Ctx, id string) error {
	if id == newDraftID {
		return c.Redirect().Status(fiber.StatusSeeOther).To("/")
	}

	err := s.deps.Dashboards.Delete(c.Context(), boardCaller(c), id)
	if err != nil {
		return boardError(err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/")
}

// save stores the draft and returns to the dashboard. A draft the service
// refuses is explained on the page.
//
// Parameters:
//   - c: the request.
//   - id: the dashboard.
//   - draft: the dashboard being edited.
//
// Returns:
//   - error: a 403 for a change the caller may not make, a failed statement,
//     or a failure to write.
func (s *Page) save(c fiber.Ctx, id string, draft *dashboards.Draft) error {
	saved, err := s.store(c, id, draft)

	switch {
	case errors.Is(err, dashboards.ErrInvalid), errors.Is(err, dashboards.ErrTooMany):
		return s.drawEdit(c, id, draft, nil, "Nothing was saved. "+refusal.Sentence(err))
	case err != nil:
		return boardError(err)
	default:
		return c.Redirect().Status(fiber.StatusSeeOther).To("/dashboards/" + saved.ID)
	}
}

// store creates a new dashboard from the draft or replaces a stored one.
//
// Parameters:
//   - c: the request.
//   - id: the dashboard, or the new draft's ID.
//   - draft: the dashboard being edited.
//
// Returns:
//   - dashboards.Dashboard: the dashboard saved.
//   - error: the service's refusal or a failed statement.
func (s *Page) store(c fiber.Ctx, id string, draft *dashboards.Draft) (dashboards.Dashboard, error) {
	var (
		saved dashboards.Dashboard
		err   error
	)

	if id == newDraftID {
		saved, err = s.deps.Dashboards.Create(c.Context(), boardCaller(c), *draft)
	} else {
		saved, err = s.deps.Dashboards.Update(c.Context(), boardCaller(c), id, *draft)
	}

	if err != nil {
		return dashboards.Dashboard{}, fmt.Errorf("save dashboard: %w", err)
	}

	return saved, nil
}

// arrange moves a widget one place earlier or later. It can also remove it.
//
// Parameters:
//   - placed: the widgets, in order.
//   - op: "left", "right", or "remove".
//   - id: the widget.
//
// Returns:
//   - []dashboards.Widget: the widgets after the step.
func arrange(placed []dashboards.Widget, op, id string) []dashboards.Widget {
	at := slices.IndexFunc(placed, func(widget dashboards.Widget) bool { return widget.ID == id })
	if at < 0 {
		return placed
	}

	switch {
	case op == "remove":
		return slices.Delete(placed, at, at+1)
	case op == "left" && at > 0:
		placed[at-1], placed[at] = placed[at], placed[at-1]
	case op == "right" && at < len(placed)-1:
		placed[at], placed[at+1] = placed[at+1], placed[at]
	default:
	}

	return placed
}

// editHref returns the path that edits a dashboard.
//
// Parameters:
//   - id: the dashboard.
//
// Returns:
//   - string: the path.
func editHref(id string) string {
	return "/dashboards/" + id + "/edit"
}

// newID returns a new widget's ID.
//
// Returns:
//   - string: the ID.
func newID() string {
	return "w" + strings.ToLower(rand.Text()[:8])
}

// overlay applies the form's name, sharing, and sizes to the draft.
//
// Parameters:
//   - c: the request.
//   - draft: the dashboard being edited.
func overlay(c fiber.Ctx, draft *dashboards.Draft) {
	draft.Name = c.FormValue("name", draft.Name)
	draft.Shared = c.FormValue("shared", strconv.FormatBool(draft.Shared)) == "true"

	for i := range draft.Layout.Widgets {
		widget := &draft.Layout.Widgets[i]

		width, err := strconv.Atoi(c.FormValue("width." + widget.ID))
		if err == nil {
			widget.Width = width
		}

		if height := c.FormValue("height." + widget.ID); height != "" {
			widget.Height = dashboards.Height(height)
		}
	}
}

// titleOf returns the title a card shows. It is the widget's own title when it
// has one. Otherwise it is the one the builder chose.
//
// Parameters:
//   - widget: the widget.
//   - built: the builder's title.
//
// Returns:
//   - string: the title.
func titleOf(widget *dashboards.Widget, built string) string {
	if widget.Title != "" {
		return widget.Title
	}

	if built == "" {
		return "Untitled"
	}

	return built
}
