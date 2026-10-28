// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"errors"
	"fmt"
	"slices"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	accountUI "github.com/nicholas-fedor/gpsu/internal/web/ui/account"
)

// zones are the time zones offered beside the server's own. A saved zone
// that is not here is offered too.
var zones = []string{
	"UTC", "America/Los_Angeles", "America/Denver", "America/Phoenix", "America/Chicago", "America/New_York",
	"America/Halifax", "America/Sao_Paulo", "Europe/London", "Europe/Paris", "Europe/Berlin", "Europe/Helsinki",
	"Europe/Moscow", "Africa/Johannesburg", "Asia/Dubai", "Asia/Kolkata", "Asia/Singapore", "Asia/Tokyo",
	"Australia/Sydney", "Pacific/Auckland",
}

// preferencesForm builds the preferences form around a user's choices.
//
// Parameters:
//   - c: the request.
//   - view: the page.
//   - chosen: the choices to show.
//
// Returns:
//   - accountUI.Preferences: the form.
//   - error: a failure to list the dashboards.
func (s *Page) preferencesForm(
	c fiber.Ctx, view *frame.Page, chosen *users.Preferences,
) (accountUI.Preferences, error) {
	caller := dashboards.Caller{Access: view.Caller.Access, Subject: view.Caller.User.Subject}

	boards, err := s.deps.Dashboards.List(c.Context(), caller)
	if err != nil {
		return accountUI.Preferences{}, fmt.Errorf("list dashboards: %w", err)
	}

	entries, err := s.deps.Themes.Catalog(c.Context())
	if err != nil {
		return accountUI.Preferences{}, fmt.Errorf("list themes: %w", err)
	}

	defaults, err := s.deps.Themes.Defaults(c.Context())
	if err != nil {
		return accountUI.Preferences{}, fmt.Errorf("read default themes: %w", err)
	}

	mode := chosen.Mode
	if mode == "" {
		mode = defaults.Mode
	}

	form := accountUI.Preferences{
		Mode: string(mode), LightTheme: chosen.LightTheme, DarkTheme: chosen.DarkTheme,
		Temperature: string(chosen.Temperature), Clock: string(chosen.Clock), TimeZone: chosen.TimeZone,
		StartDashboard: chosen.StartDashboard, DefaultRange: string(chosen.DefaultRange),
		Zones: zoneOptions(chosen.TimeZone), Dashboards: []accountUI.Option{{Value: "", Label: "First dashboard"}},
		Ranges: rangeOptions(view.Caller.Access), LightThemes: themeOptions(entries, defaults.Light, theme.Light),
		DarkThemes: themeOptions(entries, defaults.Dark, theme.Dark), Live: chosen.Live,
	}

	for _, board := range boards {
		form.Dashboards = append(form.Dashboards, accountUI.Option{Value: board.ID, Label: board.Name})
	}

	return form, nil
}

// savePreferences saves the preferences form. Preferences gpsu cannot apply
// are shown again with the reason.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to write.
func (s *Page) savePreferences(c fiber.Ctx) error {
	sent := users.Preferences{
		Mode: theme.Mode(c.FormValue("mode")), LightTheme: c.FormValue("lightTheme"),
		DarkTheme: c.FormValue("darkTheme"), Temperature: users.TemperatureUnit(c.FormValue("temperature")),
		Clock: users.Clock(c.FormValue("clock")), TimeZone: c.FormValue("timeZone"),
		StartDashboard: c.FormValue("startDashboard"), DefaultRange: access.Range(c.FormValue("defaultRange")),
		Live: c.FormValue("live") == "on",
	}

	err := s.deps.Users.SavePreferences(c.Context(), subjectOf(c), sent)
	if errors.Is(err, users.ErrInvalid) {
		return s.draw(c, fiber.StatusBadRequest, &outcome{
			form: &sent, created: nil, dialog: nil, notice: "",
			err: "The preferences were not saved. " + refusal.Sentence(err),
		})
	}

	if err != nil {
		return fmt.Errorf("save preferences: %w", err)
	}

	return changed(c, "preferences")
}

// rangeOptions lists the chart ranges a role may choose as its default.
//
// Parameters:
//   - policy: the role's policy.
//
// Returns:
//   - []accountUI.Option: the ranges, from the shortest.
func rangeOptions(policy access.Policy) []accountUI.Option {
	options := make([]accountUI.Option, 0, len(access.Ranges()))

	for _, span := range access.Ranges() {
		if policy.Allows(span) {
			options = append(options, accountUI.Option{Value: string(span), Label: span.Label()})
		}
	}

	return options
}

// themeOptions lists the themes of a kind to choose from. The site's default
// comes first under its own name.
//
// Parameters:
//   - entries: every theme.
//   - fallback: the site's default theme of the kind.
//   - kind: light or dark.
//
// Returns:
//   - []accountUI.Option: the themes.
func themeOptions(entries []theme.Entry, fallback string, kind theme.Kind) []accountUI.Option {
	options := []accountUI.Option{{Value: "", Label: "Site default"}}

	for i := range entries {
		entry := &entries[i].Theme
		if entry.Kind != kind {
			continue
		}

		if entry.ID == fallback {
			options[0].Label = "Site default (" + entry.Name + ")"
		}

		options = append(options, accountUI.Option{Value: entry.ID, Label: entry.Name})
	}

	return options
}

// zoneOptions lists the time zones to choose from. The server's own comes
// first. A saved zone that is not among the usual ones is added.
//
// Parameters:
//   - saved: the saved zone, or "".
//
// Returns:
//   - []accountUI.Option: the zones.
func zoneOptions(saved string) []accountUI.Option {
	options := make([]accountUI.Option, 0, len(zones)+2) //nolint:mnd // The server's zone and a saved one.

	options = append(options, accountUI.Option{Value: "", Label: "Server's time zone"})

	if saved != "" && !slices.Contains(zones, saved) {
		options = append(options, accountUI.Option{Value: saved, Label: saved})
	}

	for _, zone := range zones {
		options = append(options, accountUI.Option{Value: zone, Label: zone})
	}

	return options
}
