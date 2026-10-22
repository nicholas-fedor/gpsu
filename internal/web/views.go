// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/a-h/templ"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/csrf"
	"github.com/gofiber/fiber/v3/middleware/session"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// page is what a page handler has after the signed-in check: the caller,
// their preferences, and the page's shell.
type page struct {
	// preferences are the caller's preferences.
	preferences users.Preferences

	// shell is the page's shell.
	shell ui.Shell

	// caller is the signed-in user.
	caller users.Caller
}

// controlState is who controls a server's fans, said three ways.
type controlState struct {
	// short is the sidebar's few characters.
	short string

	// label is the fan control widget's label.
	label string

	// detail says more.
	detail string

	// tone is how it reads at a glance.
	tone ui.Tone
}

// signedIn lets a browser with a session through to a page, and sends one
// without a session to sign in, coming back to the page afterwards.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 for a user without access, or a failed query.
func (s *App) signedIn(c fiber.Ctx) error {
	loginID := sessionString(session.FromContext(c), keyLoginID)
	if loginID == "" {
		return c.Redirect().To("/auth/login?next=" + url.QueryEscape(c.OriginalURL()))
	}

	caller, err := s.deps.Users.Browser(c.Context(), loginID)
	if errors.Is(err, users.ErrSignedOut) {
		return c.Redirect().To("/auth/login?next=" + url.QueryEscape(c.OriginalURL()))
	}

	if err != nil {
		return accessError(err)
	}

	fiber.Locals(c, callerKey{}, caller)

	return c.Next()
}

// pageOf returns what every page shares for the signed-in caller.
//
// Parameters:
//   - c: the request.
//   - title: the page's title.
//   - active: the sidebar entry of the page.
//
// Returns:
//   - page: the caller, their preferences, and the shell.
//   - error: a failed query.
func (s *App) pageOf(c fiber.Ctx, title, active string) (page, error) {
	caller := callerOf(c)

	preferences, err := s.deps.Users.Preferences(c.Context(), caller.User.Subject)
	if err != nil {
		return page{}, fmt.Errorf("read preferences: %w", err)
	}

	theme := string(preferences.Theme)
	if preferences.Theme == users.ThemeSystem {
		theme = ""
	}

	shell := ui.Shell{
		Title: title, Version: version.Version, Theme: theme, Active: active, UserName: caller.User.Name,
		CSRFToken: csrf.TokenFromContext(c), Role: caller.User.Role,
		Servers: make([]ui.NavServer, 0, len(s.deps.Live.Servers())),
	}

	for _, server := range s.deps.Live.Servers() {
		state := s.controlOf(server.Name)

		shell.Servers = append(shell.Servers, ui.NavServer{Name: server.Name, Status: state.short, Tone: state.tone})
	}

	return page{preferences: preferences, shell: shell, caller: caller}, nil
}

// render writes a page: the shell around its content.
//
// Parameters:
//   - c: the request.
//   - shell: the page's shell.
//   - content: the page's content.
//
// Returns:
//   - error: a failure to write.
func render(c fiber.Ctx, shell ui.Shell, content templ.Component) error {
	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)

	err := ui.Page(shell).Render(templ.WithChildren(c.Context(), content), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("render page: %w", err)
	}

	return nil
}

// controlOf returns who controls a server's fans now: nobody known before
// the first tick, the iDRAC after a failed read or a hand-off, a person's
// override, or gpsu, which only watches in observe mode.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - controlState: who controls its fans.
func (s *App) controlOf(server string) controlState {
	latest, ok := s.deps.Live.Latest(server)

	switch {
	case !ok:
		return controlState{short: "…", label: "Waiting", detail: "No readings yet.", tone: ui.ToneNormal}
	case latest.ReadError != "":
		return controlState{
			short: "no data", label: "No readings", detail: "The iDRAC has the fans.", tone: ui.ToneCritical,
		}
	case latest.Observe:
		return controlState{short: "observe", label: "Observe", detail: "gpsu only watches.", tone: ui.ToneWarn}
	}

	if override := s.deps.Overrides.Get(server); override != nil {
		return overrideState(override)
	}

	if latest.Mode != control.ModeManual || latest.CommandPercent == nil {
		return controlState{short: "iDRAC", label: "iDRAC", detail: handoffDetail(latest.Reason), tone: ui.ToneWarn}
	}

	percent := strconv.Itoa(int(*latest.CommandPercent)) + "%"

	return controlState{short: percent, label: "Curve · " + percent, detail: "", tone: ui.ToneNormal}
}

// overrideState says who controls a server's fans during an override.
//
// Parameters:
//   - override: the override.
//
// Returns:
//   - controlState: its state.
func overrideState(override *control.Override) controlState {
	ends := "Ends " + override.Expires.Format("15:04") + "."
	if override.Kind == control.OverrideAuto {
		return controlState{short: "iDRAC", label: "Override · iDRAC", detail: ends, tone: ui.ToneInfo}
	}

	percent := strconv.FormatFloat(override.Percent, 'f', 0, 64) + "%"

	return controlState{short: percent + " ovr", label: "Override · " + percent, detail: ends, tone: ui.ToneInfo}
}

// handoffDetail says why the iDRAC has the fans.
//
// Parameters:
//   - reason: the governor's reason.
//
// Returns:
//   - string: the explanation.
func handoffDetail(reason control.Reason) string {
	if reason == "" {
		return "The iDRAC controls the fans."
	}

	return "Handed off: " + string(reason) + "."
}
