// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// Dashboards keeps how the site offers dashboards to everyone.
type Dashboards interface {
	// SaveSite replaces how the site offers dashboards.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - site: the new choices.
	//
	// Returns:
	//   - error: [dashboards.ErrInvalidSite] describing the first problem, or
	//     a failed statement.
	SaveSite(ctx context.Context, actor string, site dashboards.Site) error

	// Site returns how the site offers dashboards.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - dashboards.Site: the choices.
	//   - error: a failed query.
	Site(ctx context.Context) (dashboards.Site, error)

	// StartChoices returns the dashboards everyone may start on.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []dashboards.Choice: the dashboards.
	//   - error: a failed query.
	StartChoices(ctx context.Context) ([]dashboards.Choice, error)
}

// drawDashboards writes the Dashboards page.
//
// Parameters:
//   - c: the request.
//   - site: the choices to show.
//   - notice: confirms a change, or is "".
//   - problem: explains a change that failed, or is "".
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) drawDashboards(c fiber.Ctx, site *dashboards.Site, notice, problem string) error {
	view, err := s.deps.Frame.Page(c, "Settings", "settings")
	if err != nil {
		return err
	}

	choices, err := s.deps.Dashboards.StartChoices(c.Context())
	if err != nil {
		return fmt.Errorf("read start pages: %w", err)
	}

	page := settingsUI.Dashboards{
		Notice: notice, Error: problem, CSRFToken: view.Shell.CSRFToken, Start: site.Start,
		Tabs: tabsOf("dashboards"), BuiltIns: nil, Starts: make([]settingsUI.Option, 0, len(choices)),
	}

	if page.Start == "" {
		page.Start = dashboards.DefaultID
	}

	for _, shown := range dashboards.BuiltIns() {
		page.BuiltIns = append(page.BuiltIns, settingsUI.BuiltIn{
			ID: shown.ID, Name: shown.Name, Enabled: !slices.Contains(site.Hidden, shown.ID),
		})
	}

	for _, choice := range choices {
		label := choice.Name
		if !choice.BuiltIn {
			label += " · Shared"
		}

		page.Starts = append(page.Starts, settingsUI.Option{Value: choice.ID, Label: label})
	}

	return frame.Render(c, view.Shell, settingsUI.DashboardsPage(page))
}

// saveDashboards replaces how the site offers dashboards from the form. The
// switches name the enabled built-in dashboards. The rest are turned off.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to redirect or write.
func (s *Page) saveDashboards(c fiber.Ctx) error {
	enabled := c.Request().PostArgs().PeekMulti("enabled")
	site := dashboards.Site{Hidden: nil, Start: c.FormValue("start")}

	for _, shown := range dashboards.BuiltIns() {
		if !slices.ContainsFunc(enabled, func(id []byte) bool { return string(id) == shown.ID }) {
			site.Hidden = append(site.Hidden, shown.ID)
		}
	}

	if site.Start == dashboards.DefaultID {
		site.Start = ""
	}

	err := s.deps.Dashboards.SaveSite(c.Context(), authz.CallerOf(c).User.Subject, site)
	if errors.Is(err, dashboards.ErrInvalidSite) {
		c.Status(fiber.StatusBadRequest)

		return s.drawDashboards(c, &site, "", "Nothing was saved. "+refusal.Sentence(err))
	}

	if err != nil {
		return fmt.Errorf("save dashboard choices: %w", err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/dashboards?done=saved")
}

// showDashboards draws the Dashboards page. ?done=saved confirms a change.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) showDashboards(c fiber.Ctx) error {
	site, err := s.deps.Dashboards.Site(c.Context())
	if err != nil {
		return fmt.Errorf("read dashboard choices: %w", err)
	}

	notice := ""
	if c.Query("done") == doneSaved {
		notice = "Dashboard settings saved."
	}

	return s.drawDashboards(c, &site, notice, "")
}
