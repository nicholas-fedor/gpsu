// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package pages

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	serverUI "github.com/nicholas-fedor/gpsu/internal/web/ui/server"
)

// errBadOverride says an override form cannot be read.
var errBadOverride = errors.New("choose a fixed speed or a hand-off, a speed, and a duration of up to a day")

// endOverride ends a server's override early, then shows the server again.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404 for a request that cannot be applied, or a failure
//     to store the change.
func (s *Pages) endOverride(c fiber.Ctx) error {
	name := c.Params("name")
	if _, ok := s.deps.Configs[name]; !ok {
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

// reviewOverride shows a server with the override its form asks for, to
// confirm before it is set.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a server gpsu does not control, or a failed query.
func (s *Pages) reviewOverride(c fiber.Ctx) error {
	view, server, err := s.serverView(c)
	if err != nil {
		return err
	}

	request, err := requestOf(c.Query("kind"), c.Query("percent"), c.Query("duration"))
	if err != nil {
		server.Error = err.Error()
	} else {
		server.Confirm = confirmOf(server.Name, request, s.now().In(locationOf(view.preferences)), view.preferences)
	}

	return render(c, view.shell, serverUI.Page(server))
}

// setOverride sets the override a confirmed review asks for, then shows the
// server again, or shows why it could not be set.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404 for a request that cannot be applied, or a failure
//     to store it.
func (s *Pages) setOverride(c fiber.Ctx) error {
	name := c.Params("name")
	if _, ok := s.deps.Configs[name]; !ok {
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

// serverError shows a server with why a change failed.
//
// Parameters:
//   - c: the request.
//   - cause: why the change failed.
//
// Returns:
//   - error: a failed query.
func (s *Pages) serverError(c fiber.Ctx, cause error) error {
	view, server, err := s.serverView(c)
	if err != nil {
		return err
	}

	server.Error = "The override was not set: " + cause.Error()

	c.Status(fiber.StatusBadRequest)

	return render(c, view.shell, serverUI.Page(server))
}

// activeOverride describes a server's override in effect, with who set it
// for a role that may see that.
//
// Parameters:
//   - view: the page.
//   - server: the server's name.
//
// Returns:
//   - *serverUI.ActiveOverride: the override, or nil for none.
func (s *Pages) activeOverride(view *page, server string) *serverUI.ActiveOverride {
	override := s.deps.Overrides.Get(server)
	if override == nil {
		return nil
	}

	active := &serverUI.ActiveOverride{
		Label: "Fixed at " + strconv.FormatFloat(override.Percent, 'f', 0, 64) + "%",
		Ends:  "Ends at " + clockTime(override.Expires.In(locationOf(view.preferences)), view.preferences) + ".",
		By:    "", CanEnd: view.caller.User.Role.Allows(auth.RoleOperator),
	}

	if override.Kind == control.OverrideAuto {
		active.Label = "Handed to the iDRAC"
	}

	if view.caller.Access.Can(access.SeeOverrideActors) {
		active.By = override.Actor
	}

	return active
}

// overrideForm returns the override form a caller's role allows, or nil for
// none.
//
// Parameters:
//   - caller: the signed-in user.
//   - server: the server's name.
//   - config: the server's configuration.
//
// Returns:
//   - *serverUI.OverrideForm: the form.
func overrideForm(caller *users.Caller, server string, config *control.Config) *serverUI.OverrideForm {
	form := &serverUI.OverrideForm{
		Server: server, Percent: "40", MinPercent: strconv.FormatFloat(config.Limits.MinPercent, 'f', -1, 64),
		Durations: make([]serverUI.DurationOption, 0, len(overrides.Presets)),
		CanFixed:  caller.User.Role.Allows(auth.RoleOperator), CanHandOff: caller.Access.Can(access.HandToIDRAC),
	}

	if !form.CanFixed && !form.CanHandOff {
		return nil
	}

	for _, duration := range overrides.Presets {
		form.Durations = append(form.Durations, serverUI.DurationOption{
			Value: duration.String(), Label: durationLabel(duration), Selected: duration == overrides.DefaultDuration,
		})
	}

	return form
}

// confirmOf asks to confirm an override, saying what it does and until
// when.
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
	until := clockTime(now.Add(request.Duration), preferences)
	confirm := &serverUI.OverrideConfirm{
		Question: fmt.Sprintf("Run %s's fans at %g%% for %s?",
			server, request.Percent, durationLabel(request.Duration)),
		Detail: fmt.Sprintf("gpsu holds this speed within the hard limits until %s, and still hands off to the "+
			"iDRAC past a hand-off temperature.", until),
		Kind: string(request.Kind), Percent: strconv.FormatFloat(request.Percent, 'f', -1, 64),
		Duration: request.Duration.String(), Action: "Set override",
	}

	if request.Kind == control.OverrideAuto {
		confirm.Question = fmt.Sprintf("Hand %s's fans to the iDRAC for %s?", server, durationLabel(request.Duration))
		confirm.Detail = fmt.Sprintf("The iDRAC runs the fans at its own, higher speed until %s, when gpsu takes "+
			"them back.", until)
		confirm.Action = "Hand to iDRAC"
	}

	return confirm
}

// requestOf reads an override from a form: its kind, its speed for a fixed
// one, and its duration.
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

	request.Duration, err = time.ParseDuration(duration)
	if err != nil || request.Duration <= 0 || request.Duration > overrides.Longest {
		return overrides.Request{}, errBadOverride
	}

	switch request.Kind {
	case control.OverrideFixed:
		request.Percent, err = strconv.ParseFloat(percent, 64)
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

// durationLabel names a duration, such as "30 minutes" or "2 hours".
//
// Parameters:
//   - duration: the duration.
//
// Returns:
//   - string: its name.
func durationLabel(duration time.Duration) string {
	switch {
	case duration < time.Hour:
		return fmt.Sprintf("%d minutes", int(duration.Minutes()))
	case duration == time.Hour:
		return "1 hour"
	default:
		return strconv.FormatFloat(duration.Hours(), 'f', -1, 64) + " hours"
	}
}

// clockTime formats a time of day on the caller's clock.
//
// Parameters:
//   - at: the time, in the caller's time zone.
//   - preferences: the caller's preferences.
//
// Returns:
//   - string: the time, such as "14:30" or "2:30 PM".
func clockTime(at time.Time, preferences users.Preferences) string {
	if preferences.Clock == users.Clock12 {
		return at.Format("3:04 PM")
	}

	return at.Format("15:04")
}
