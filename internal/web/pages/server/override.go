// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	serverUI "github.com/nicholas-fedor/gpsu/internal/web/ui/server"
)

// errBadOverride says an override form cannot be read.
var errBadOverride = errors.New("choose a fixed speed or a handoff and pick a duration from the list")

// activeOverride describes a server's active override. It names who set it for
// a role that may see that. The fans don't follow it while a safety limit
// overrules it. The card therefore names the override and not what they do.
//
// Parameters:
//   - view: the page.
//   - server: the server's name.
//
// Returns:
//   - *serverUI.ActiveOverride: the override, or nil for none.
func (s *Page) activeOverride(view *frame.Page, server string) *serverUI.ActiveOverride {
	override := s.deps.Overrides.Get(server)
	if override == nil {
		return nil
	}

	active := &serverUI.ActiveOverride{
		Label: "Override · " + strconv.FormatFloat(override.Percent, 'f', 0, 64) + "%",
		Ends:  "Ends at " + view.Preferences.ClockTime(override.Expires.In(view.Preferences.Location())) + ".",
		By:    "", CanEnd: view.Caller.User.Role.Allows(auth.RoleOperator),
	}

	if override.Kind == control.OverrideAuto {
		active.Label = "Override · iDRAC auto"
	}

	if view.Caller.Access.Can(access.SeeOverrideActors) {
		active.By = override.Actor
	}

	return active
}

// endOverride ends a server's override early. It then shows the server again.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404 for a request that cannot be applied, or a failure
//     to store the change.
func (s *Page) endOverride(c fiber.Ctx) error {
	name := c.Params("name")
	if _, ok := s.deps.Configs.Config(name); !ok {
		return fiber.ErrNotFound
	}

	err := s.deps.Overrides.Clear(c.Context(), actorOf(c), name)
	if errors.Is(err, overrides.ErrForbidden) {
		return authz.ErrForbidden
	}

	if err != nil {
		return fmt.Errorf("end override: %w", err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/servers/" + name)
}

// handAll hands every server to the iDRAC. It then goes back to the page the
// form was on.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 for a role that may not hand off, the servers that could
//     not be handed off, or a failure to redirect.
func (s *Page) handAll(c fiber.Ctx) error {
	err := s.deps.Overrides.HandAll(c.Context(), actorOf(c), s.deps.Configs.Names())
	if errors.Is(err, overrides.ErrForbidden) {
		return authz.ErrForbidden
	}

	if err != nil {
		return fmt.Errorf("hand all to the iDRAC: %w", err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).Back("/")
}

// reviewOverride shows a server with the override its form asks for. The caller
// confirms it before it is set.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a server gpsu does not control, or a failed query.
func (s *Page) reviewOverride(c fiber.Ctx) error {
	view, server, err := s.serverView(c)
	if err != nil {
		return err
	}

	choices, err := s.deps.Defaults.Overrides(c.Context())
	if err != nil {
		return fmt.Errorf("read override choices: %w", err)
	}

	request, err := requestOf(c.Query("kind"), c.Query("percent"), c.Query("duration"))
	if err == nil && request.Duration > choices.Longest {
		err = errBadOverride
	}

	if err != nil {
		server.Error = err.Error()
	} else {
		server.Confirm = confirmOf(server.Name, request, s.now().In(view.Preferences.Location()), view.Preferences)
	}

	return frame.Render(c, view.Shell, serverUI.Page(server))
}

// serverError shows a server with why a change failed.
//
// Parameters:
//   - c: the request.
//   - cause: why the change failed.
//
// Returns:
//   - error: a failed query.
func (s *Page) serverError(c fiber.Ctx, cause error) error {
	view, server, err := s.serverView(c)
	if err != nil {
		return err
	}

	server.Error = "The override was not set. " + refusal.Sentence(cause)

	c.Status(fiber.StatusBadRequest)

	return frame.Render(c, view.Shell, serverUI.Page(server))
}

// setOverride sets the override a confirmed review asks for. It then shows the
// server again. When the override cannot be set, it shows why.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404 for a request that cannot be applied, or a failure
//     to store it.
func (s *Page) setOverride(c fiber.Ctx) error {
	name := c.Params("name")
	if _, ok := s.deps.Configs.Config(name); !ok {
		return fiber.ErrNotFound
	}

	request, err := requestOf(c.FormValue("kind"), c.FormValue("percent"), c.FormValue("duration"))
	if err == nil {
		_, err = s.deps.Overrides.Set(c.Context(), actorOf(c), name, request)
	}

	switch {
	case err == nil:
		return c.Redirect().Status(fiber.StatusSeeOther).To("/servers/" + name)
	case errors.Is(err, overrides.ErrForbidden):
		return authz.ErrForbidden
	case errors.Is(err, overrides.ErrInvalid), errors.Is(err, errBadOverride):
		return s.serverError(c, err)
	default:
		return fmt.Errorf("set override: %w", err)
	}
}

// overrideForm returns the override form a caller's role allows. It returns nil
// when the role allows none.
//
// Parameters:
//   - caller: the signed-in user.
//   - server: the server's name.
//   - config: the server's configuration.
//   - choices: the durations it offers.
//
// Returns:
//   - *serverUI.OverrideForm: the form.
func overrideForm(
	caller *users.Caller, server string, config *control.Config, choices *defaults.Overrides,
) *serverUI.OverrideForm {
	form := &serverUI.OverrideForm{
		Server: server, Percent: "40", MinPercent: strconv.FormatFloat(config.Limits.MinPercent, 'f', -1, 64),
		Durations: make([]serverUI.DurationOption, 0, len(choices.Presets)),
		CanFixed:  caller.User.Role.Allows(auth.RoleOperator), CanHandOff: caller.Access.Can(access.HandToIDRAC),
	}

	if !form.CanFixed && !form.CanHandOff {
		return nil
	}

	for _, duration := range choices.Presets {
		form.Durations = append(form.Durations, serverUI.DurationOption{
			Value: duration.String(), Label: defaults.Label(duration), Selected: duration == choices.Start,
		})
	}

	return form
}

// confirmOf asks to confirm an override. It says what the override does and
// until when.
//
// Parameters:
//   - server: the server's name.
//   - request: the override.
//   - now: the current time, in the caller's time zone.
//   - preferences: the caller's preferences.
//
// Returns:
//   - *serverUI.OverrideConfirm: the question.
func confirmOf(
	server string, request overrides.Request, now time.Time, preferences users.Preferences,
) *serverUI.OverrideConfirm {
	until := preferences.ClockTime(now.Add(request.Duration))
	confirm := &serverUI.OverrideConfirm{
		Question: fmt.Sprintf("Run %s's fans at %g%% for %s?",
			server, request.Percent, defaults.Label(request.Duration)),
		Detail: fmt.Sprintf("gpsu holds this speed within the hard limits until %s. A temperature past its limit "+
			"still runs the fans at their maximum.", until),
		Kind: string(request.Kind), Percent: strconv.FormatFloat(request.Percent, 'f', -1, 64),
		Duration: request.Duration.String(), Action: "Set override",
	}

	if request.Kind == control.OverrideAuto {
		confirm.Question = fmt.Sprintf("Hand off %s's fans to the iDRAC for %s?",
			server, defaults.Label(request.Duration))
		confirm.Detail = fmt.Sprintf("The iDRAC runs the fans at its own speed until %s. gpsu then takes "+
			"control back.", until)
		confirm.Action = "Hand off to iDRAC"
	}

	return confirm
}

// requestOf reads an override's kind and duration from a form. A fixed
// override also has a speed. The overrides service decides how long an
// override may last.
//
// Parameters:
//   - kind: "fixed" or "auto".
//   - percent: the speed, for a fixed speed.
//   - duration: the duration, such as "2h0m0s".
//
// Returns:
//   - overrides.Request: the override.
//   - error: errBadOverride for a form that cannot be read.
func requestOf(kind, percent, duration string) (overrides.Request, error) {
	request := overrides.Request{Kind: control.OverrideKind(kind), Duration: 0, Percent: 0}

	var err error

	request.Duration, err = util.ParsePositiveDuration(duration)
	if err != nil {
		return overrides.Request{}, errBadOverride
	}

	switch request.Kind {
	case control.OverrideFixed:
		request.Percent, err = util.ParseNumber(percent)
		if err != nil {
			return overrides.Request{}, errBadOverride
		}
	case control.OverrideAuto:
	default:
		return overrides.Request{}, errBadOverride
	}

	return request, nil
}

// actorOf returns the request's user as the overrides see them.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - overrides.Actor: the user.
func actorOf(c fiber.Ctx) overrides.Actor {
	caller := authz.CallerOf(c)

	return overrides.Actor{Access: caller.Access, Subject: caller.User.Subject, Role: caller.User.Role}
}
