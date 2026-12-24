// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package frame

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/csrf"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/version"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// Inventory lists the servers gpsu keeps, running or not.
type Inventory interface {
	// List returns every server sorted by name.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []inventory.Server: the servers.
	//   - error: a failed query.
	List(ctx context.Context) ([]inventory.Server, error)
}

// Users reads the signed-in user's preferences.
type Users interface {
	// Preferences returns a user's preferences.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the user.
	//
	// Returns:
	//   - users.Preferences: the preferences.
	//   - error: a failed query.
	Preferences(ctx context.Context, subject string) (users.Preferences, error)
}

// Themes picks the themes a page draws with.
type Themes interface {
	// Pick returns the themes of a choice. Its empty fields take the site's
	// defaults.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - choice: the themes someone picked.
	//
	// Returns:
	//   - theme.Selection: the themes.
	//   - error: a failed query.
	Pick(ctx context.Context, choice theme.Choice) (theme.Selection, error)
}

// Overrides reads the servers' active overrides.
type Overrides interface {
	// Get returns a server's active override.
	//
	// Parameters:
	//   - server: the server's name.
	//
	// Returns:
	//   - *control.Override: the override, or nil for none.
	Get(server string) *control.Override
}

// Configs looks up each server's controller configuration.
type Configs interface {
	// Config returns a server's configuration.
	//
	// Parameters:
	//   - name: the server's name.
	//
	// Returns:
	//   - control.Config: the configuration.
	//   - bool: false for an unknown server.
	Config(name string) (control.Config, bool)

	// Names returns every server's name in order.
	//
	// Returns:
	//   - []string: the names.
	Names() []string
}

// Deps are what the frame draws from.
type Deps struct {
	// Users reads preferences.
	Users Users

	// Overrides reads overrides.
	Overrides Overrides

	// Themes picks the caller's themes.
	Themes Themes

	// Live is the servers' live state.
	Live *live.Hub

	// Configs holds each server's configuration by name.
	Configs Configs

	// Inventory lists every server, or is nil to list only the running ones.
	Inventory Inventory
}

// Frame builds what every signed-in page shares.
type Frame struct {
	// deps are what it draws from.
	deps Deps
}

// Page is what a page handler has after the signed-in check.
type Page struct {
	// Preferences are the caller's preferences.
	Preferences users.Preferences

	// Shell is the page's shell.
	Shell layout.Shell

	// Caller is the signed-in user.
	Caller users.Caller
}

// asOfLayout formats when a page's readings are from.
const asOfLayout = time.TimeOnly

// New returns a frame.
//
// Parameters:
//   - deps: what it draws from.
//
// Returns:
//   - *Frame: the frame.
func New(deps Deps) *Frame {
	return &Frame{deps: deps}
}

// AsOf formats when a page's readings are from in the caller's time zone.
// The live bar shows it under its "As of" label.
//
// Parameters:
//   - at: when the readings are from.
//   - preferences: the caller's preferences.
//
// Returns:
//   - string: the time, such as "14:30:05".
func AsOf(at time.Time, preferences *users.Preferences) string {
	return at.In(preferences.Location()).Format(asOfLayout)
}

// Temperature formats a Celsius temperature in the viewer's unit.
//
// Parameters:
//   - celsius: the temperature.
//   - degrees: the unit from [users.Preferences.Degrees].
//   - convert: converts a Celsius temperature to it.
//
// Returns:
//   - string: the text, such as "75 °C".
func Temperature(celsius float64, degrees string, convert func(float64) float64) string {
	return chart.FormatValue(convert(celsius)) + "\u00a0" + degrees
}

// Render writes a page with its shell around its content.
//
// Parameters:
//   - c: the request.
//   - shell: the page's shell.
//   - content: the page's content.
//
// Returns:
//   - error: a failure to write.
func Render(c fiber.Ctx, shell layout.Shell, content templ.Component) error {
	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)

	err := layout.Page(shell).Render(templ.WithChildren(c.Context(), content), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("render page: %w", err)
	}

	return nil
}

// Page returns what every page shares for the signed-in caller.
//
// Parameters:
//   - c: the request.
//   - title: the page's title.
//   - active: the sidebar entry of the page.
//
// Returns:
//   - Page: the caller, their preferences, and the shell.
//   - error: a failed query.
func (f *Frame) Page(c fiber.Ctx, title, active string) (Page, error) {
	caller := authz.CallerOf(c)

	preferences, err := f.Preferences(c.Context(), caller.User.Subject)
	if err != nil {
		return Page{}, err
	}

	selection, err := f.deps.Themes.Pick(c.Context(), preferences.Themes())
	if err != nil {
		return Page{}, fmt.Errorf("pick themes: %w", err)
	}

	c.SetContext(layout.WithThemes(c.Context(), layout.ThemesOf(&selection)))

	shell := layout.Shell{
		Title: title, Version: version.Version, Active: active, UserName: caller.User.Name,
		CSRFToken: csrf.TokenFromContext(c), Role: caller.User.Role,
		Servers: make([]layout.NavServer, 0, len(f.deps.Live.Servers())), Stream: "", Pause: c.Path() + "?live=off",
		Resume: "", AsOf: AsOf(f.now(), &preferences), Readouts: nil, Attention: ui.ToneNormal,
	}

	shell.Attention, err = f.Attention(c.Context())
	if err != nil {
		return Page{}, err
	}

	if c.Query("live") == "off" {
		shell.Resume = c.Path()
	} else {
		shell.Stream = "/live"
		if _, ok := f.deps.Configs.Config(active); ok {
			shell.Stream += "?server=" + url.QueryEscape(active)
		}
	}

	for _, server := range f.deps.Live.Servers() {
		shell.Servers = append(shell.Servers, f.Control(server.Name).Nav(server.Name))
	}

	return Page{Preferences: preferences, Shell: shell, Caller: caller}, nil
}

// Preferences returns a user's preferences.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//
// Returns:
//   - users.Preferences: the preferences.
//   - error: a failed query.
func (f *Frame) Preferences(ctx context.Context, subject string) (users.Preferences, error) {
	preferences, err := f.deps.Users.Preferences(ctx, subject)
	if err != nil {
		return users.Preferences{}, fmt.Errorf("read preferences: %w", err)
	}

	return preferences, nil
}

// now returns the current time.
//
// Returns:
//   - [time.Time]: the time.
func (*Frame) now() time.Time {
	return time.Now()
}

// Follow tells the page's live stream about more that the page shows. The
// stream then keeps that current too. The Overview passes its dashboard this
// way. A paused page has no stream. Follow does nothing for it. It leaves out an
// empty value.
//
// Parameters:
//   - key: the stream's query parameter.
//   - value: its value.
func (p *Page) Follow(key, value string) {
	if p.Shell.Stream == "" || value == "" {
		return
	}

	separator := "?"
	if strings.Contains(p.Shell.Stream, "?") {
		separator = "&"
	}

	p.Shell.Stream += separator + key + "=" + url.QueryEscape(value)
}
