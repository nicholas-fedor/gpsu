// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package credentials

import (
	"strconv"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// Times.
const (
	// activeWithin is how recently a login was used to show as active now.
	activeWithin = 2 * time.Minute

	// DateLayout formats a token's dates.
	DateLayout = time.DateOnly
)

// browsers name a browser from its User-Agent. They are checked in order. Edge
// and Chrome both claim Safari. They come first.
var browsers = []struct {
	// token is what the User-Agent holds.
	token string

	// name is the browser's name.
	name string
}{
	{"Edg/", "Edge"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"},
}

// systems name an operating system from a User-Agent. They are checked in
// order. Android claims Linux and iOS claims Mac OS X. They come first.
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

// Logins returns the rows of a user's logins.
//
// Parameters:
//   - logins: the logins, newest first.
//   - current: the login of the viewer's browser, marked as theirs.
//   - preferences: the viewer's preferences.
//   - now: the current time.
//
// Returns:
//   - []ui.Login: the rows.
func Logins(logins []store.Login, current string, preferences *users.Preferences, now time.Time) []ui.Login {
	rows := make([]ui.Login, 0, len(logins))

	for i := range logins {
		login := &logins[i]
		active := Stamp(login.LastSeen, preferences)

		if now.Sub(login.LastSeen) < activeWithin {
			active = "now"
		}

		rows = append(rows, ui.Login{
			ID: login.ID, Kind: kindOf(login.Kind), Client: clientOf(login), Address: login.Address,
			Started: Stamp(login.Created, preferences), LastActive: active, Current: login.ID == current,
		})
	}

	return rows
}

// Stamp formats a time as a month, a day, and a time of day.
//
// Parameters:
//   - at: the time.
//   - preferences: the viewer's preferences.
//
// Returns:
//   - string: the stamp, such as "10-21 08:40".
func Stamp(at time.Time, preferences *users.Preferences) string {
	local := at.In(preferences.Location())

	return local.Format("01-02") + " " + preferences.ClockTime(local)
}

// SecondFactor returns how an account's second factor reads.
//
// Parameters:
//   - status: the account's app and recovery codes.
//   - preferences: the viewer's preferences.
//
// Returns:
//   - ui.SecondFactor: the second factor.
func SecondFactor(status *factors.Status, preferences *users.Preferences) ui.SecondFactor {
	factor := ui.SecondFactor{
		Added: "", LastUsed: "never", RecoveryCodes: strconv.Itoa(status.RecoveryCodes), Passkeys: status.Passkeys,
		App: status.App, Enabled: status.Enabled(),
	}

	if status.App {
		factor.Added = Stamp(status.Added, preferences)
	}

	if !status.LastUsed.IsZero() {
		factor.LastUsed = Stamp(status.LastUsed, preferences)
	}

	return factor
}

// Tokens returns the rows of a user's API tokens. A token that ends within
// the warning is marked.
//
// Parameters:
//   - tokens: the tokens, newest first.
//   - preferences: the viewer's preferences.
//   - now: the current time.
//   - warning: how close to its end a token stands out.
//
// Returns:
//   - []ui.Token: the rows.
func Tokens(tokens []users.Token, preferences *users.Preferences, now time.Time, warning time.Duration) []ui.Token {
	rows := make([]ui.Token, 0, len(tokens))

	for i := range tokens {
		token := &tokens[i]
		lastUsed := "never"

		if token.LastUsed != nil {
			lastUsed = Stamp(*token.LastUsed, preferences)
		}

		rows = append(rows, ui.Token{
			ID: token.ID, Name: token.Name, LastUsed: lastUsed, Expires: token.Expires.Format(DateLayout),
			Soon: token.Expires.Sub(now) < warning,
		})
	}

	return rows
}

// clientOf names what signed in. An example is "Firefox on Linux".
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
