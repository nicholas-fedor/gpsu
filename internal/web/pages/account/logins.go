// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	accountUI "github.com/nicholas-fedor/gpsu/internal/web/ui/account"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// activeWithin is how recently a login was used to show as active now.
const activeWithin = 2 * time.Minute

// browsers name a browser from its User-Agent, checked in order. Edge and
// Chrome both claim Safari, so they come first.
var browsers = []struct {
	// token is what the User-Agent holds.
	token string

	// name is the browser's name.
	name string
}{
	{"Edg/", "Edge"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"},
}

// systems name an operating system from a User-Agent, checked in order.
// Android claims Linux and iOS claims Mac OS X. They come first.
var systems = []struct {
	// token is what the User-Agent holds.
	token string

	// name is the system's name.
	name string
}{
	{"Android", "Android"},
	{"iPhone", "iOS"},
	{"iPad", "iOS"},
	{"Windows", "Windows"},
	{"Mac OS X", "macOS"},
	{"Linux", "Linux"},
}

// revokeLogin ends one of the user's logins and their live streams.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a login that is not the user's, or a failed statement.
func (s *Page) revokeLogin(c fiber.Ctx) error {
	subject := subjectOf(c)

	err := s.deps.Users.RevokeLogin(c.Context(), subject, subject, c.Params("id"))
	if err != nil {
		return notFound(err, "revoke login")
	}

	s.deps.Live.Disconnect(subject)

	return changed(c, "login")
}

// signOutEverywhere ends every login and token the user has, this browser's
// too. It then shows the signed-out page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to write.
func (s *Page) signOutEverywhere(c fiber.Ctx) error {
	subject := subjectOf(c)

	err := s.deps.Users.SignOutEverywhere(c.Context(), subject, subject)
	if err != nil {
		return notFound(err, "sign out everywhere")
	}

	s.deps.Live.Disconnect(subject)

	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)

	err = layout.SignedOut(version.Version).Render(c.Context(), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("render signed-out page: %w", err)
	}

	return nil
}

// clientOf names what signed in, such as "Firefox on Linux".
//
// Parameters:
//   - login: the login.
//
// Returns:
//   - string: the client's name.
func clientOf(login *store.Login) string {
	if login.Kind == store.LoginCLI {
		return "Command line"
	}

	browser, system := "Browser", ""

	for _, known := range browsers {
		if strings.Contains(login.UserAgent, known.token) {
			browser = known.name

			break
		}
	}

	for _, known := range systems {
		if strings.Contains(login.UserAgent, known.token) {
			system = known.name

			break
		}
	}

	if system == "" {
		return browser
	}

	return browser + " on " + system
}

// kindOf names how a login signed in.
//
// Parameters:
//   - kind: the login's kind.
//
// Returns:
//   - string: "Browser" or "CLI".
func kindOf(kind string) string {
	if kind == store.LoginCLI {
		return "CLI"
	}

	return "Browser"
}

// loginsOf lists the user's logins for the page.
//
// Parameters:
//   - logins: the logins, newest first.
//   - view: the page.
//   - now: the current time.
//
// Returns:
//   - []accountUI.Login: the logins.
func loginsOf(logins []store.Login, view *frame.Page, now time.Time) []accountUI.Login {
	listed := make([]accountUI.Login, 0, len(logins))

	for i := range logins {
		login := &logins[i]
		active := stamp(login.LastSeen, &view.Preferences)

		if now.Sub(login.LastSeen) < activeWithin {
			active = "now"
		}

		listed = append(listed, accountUI.Login{
			ID: login.ID, Kind: kindOf(login.Kind), Client: clientOf(login), Address: login.Address,
			Started: stamp(login.Created, &view.Preferences), LastActive: active,
			Current: login.ID == view.Caller.LoginID,
		})
	}

	return listed
}

// stamp formats a time as a month, a day, and a time of day.
//
// Parameters:
//   - at: the time.
//   - preferences: the user's preferences.
//
// Returns:
//   - string: the stamp, such as "10-21 08:40".
func stamp(at time.Time, preferences *users.Preferences) string {
	local := at.In(preferences.Location())

	return local.Format("01-02") + " " + preferences.ClockTime(local)
}
