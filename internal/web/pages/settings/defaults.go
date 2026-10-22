// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// Defaults reads and changes the choices forms offer and start with.
type Defaults interface {
	// Choices returns what an admin may pick each default from.
	//
	// Returns:
	//   - defaults.Choices: the choices.
	Choices() defaults.Choices

	// Get returns the defaults that apply now.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - defaults.Defaults: the defaults.
	//   - error: a failed query.
	Get(ctx context.Context) (defaults.Defaults, error)

	// Reset returns every default to its built-in value.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//
	// Returns:
	//   - error: a failed statement.
	Reset(ctx context.Context, actor string) error

	// Save replaces the defaults.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - chosen: the new defaults.
	//
	// Returns:
	//   - error: [defaults.ErrInvalid] describing the first problem, or a
	//     failed statement.
	Save(ctx context.Context, actor string, chosen defaults.Defaults) error
}

// Form fields of the Defaults page.
const (
	// fieldPresets offers override presets.
	fieldPresets = "presets"

	// fieldStart is the preset an override form starts with.
	fieldStart = "start"

	// fieldLongest is the longest an override may last.
	fieldLongest = "longest"

	// fieldHandAll is how long handing all to the iDRAC lasts.
	fieldHandAll = "handAll"

	// fieldLifetimes offers token lifetimes.
	fieldLifetimes = "lifetimes"

	// fieldLifetime is the lifetime a token form starts with.
	fieldLifetime = "lifetime"

	// fieldWarning is how close to its end a token stands out.
	fieldWarning = "warning"
)

// defaultsNotices confirm each change after the page is drawn again.
var defaultsNotices = map[string]string{
	"saved": "Defaults saved.",
	"reset": "Every default is back to its built-in value.",
}

// errBadDefaults refuses a form that cannot be read.
var errBadDefaults = errors.New("defaults: a choice is not a duration")

// drawDefaults writes the Defaults page.
//
// Parameters:
//   - c: the request.
//   - status: the response's status code.
//   - notice: confirms a change, or is "".
//   - problem: explains a change that failed, or is "".
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) drawDefaults(c fiber.Ctx, status int, notice, problem string) error {
	view, err := s.deps.Frame.Page(c, "Settings", "settings")
	if err != nil {
		return err
	}

	current, err := s.deps.Defaults.Get(c.Context())
	if err != nil {
		return fmt.Errorf("read defaults: %w", err)
	}

	page := settingsUI.Defaults{
		Notice: notice, Error: problem, CSRFToken: view.Shell.CSRFToken, Tabs: tabsOf("defaults"),
		Cards: cardsOf(&current, s.deps.Defaults.Choices()), Changed: current.Changed,
	}

	c.Status(status)

	return frame.Render(c, view.Shell, settingsUI.DefaultsPage(page))
}

// resetDefaults returns every default to its built-in value.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to redirect.
func (s *Page) resetDefaults(c fiber.Ctx) error {
	err := s.deps.Defaults.Reset(c.Context(), authz.CallerOf(c).User.Subject)
	if err != nil {
		return fmt.Errorf("reset defaults: %w", err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/defaults?done=reset")
}

// saveDefaults saves the Defaults form. A form the service refuses is
// explained on the page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to write.
func (s *Page) saveDefaults(c fiber.Ctx) error {
	chosen, err := defaultsOf(c)
	if err == nil {
		err = s.deps.Defaults.Save(c.Context(), authz.CallerOf(c).User.Subject, chosen)
	}

	switch {
	case errors.Is(err, errBadDefaults):
		return s.drawDefaults(c, fiber.StatusBadRequest, "", "Nothing was saved. That form cannot be read.")
	case errors.Is(err, defaults.ErrInvalid):
		return s.drawDefaults(c, fiber.StatusBadRequest, "", "Nothing was saved. "+sentence(err, defaults.ErrInvalid))
	case err != nil:
		return fmt.Errorf("save defaults: %w", err)
	default:
		return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/defaults?done=saved")
	}
}

// showDefaults draws the Defaults page. ?done= names a change just made.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) showDefaults(c fiber.Ctx) error {
	return s.drawDefaults(c, fiber.StatusOK, defaultsNotices[c.Query("done")], "")
}

// cardsOf builds the Defaults page's cards from the defaults that apply.
//
// Parameters:
//   - current: the defaults that apply.
//   - choices: what each default may be.
//
// Returns:
//   - []settingsUI.Card: the cards.
func cardsOf(current *defaults.Defaults, choices defaults.Choices) []settingsUI.Card {
	ceiling := choices.Longest[len(choices.Longest)-1]

	return []settingsUI.Card{
		{
			ID: "overrides", Title: "Overrides",
			Picks: []settingsUI.Pick{
				pickOf(fieldPresets, "Durations offered", choices.Presets, current.Overrides.Presets),
			},
			Fields: []settingsUI.Field{
				fieldOf(fieldStart, "Form starts on", "", choices.Presets, current.Overrides.Start),
				fieldOf(fieldLongest, "Longest allowed",
					"The configuration file caps this at "+defaults.Label(ceiling)+".", choices.Longest,
					current.Overrides.Longest),
				fieldOf(fieldHandAll, "Hand all to the iDRAC lasts", "The button on the Overview uses this.",
					choices.Presets, current.Overrides.HandAll),
			},
		},
		{
			ID: "tokens", Title: "API tokens",
			Picks: []settingsUI.Pick{
				pickOf(fieldLifetimes, "Lifetimes offered", choices.Lifetimes, current.Tokens.Lifetimes),
			},
			Fields: []settingsUI.Field{
				fieldOf(fieldLifetime, "Form starts on", "", choices.Lifetimes, current.Tokens.Start),
				fieldOf(fieldWarning, "Warn before expiry", "A token this close to its end stands out in token lists.",
					choices.Warnings, current.Tokens.Warning),
			},
		},
	}
}

// defaultsOf reads the Defaults form. A choice left off is sent as nothing.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - defaults.Defaults: the defaults chosen.
//   - error: [errBadDefaults] for a choice that is not a duration.
func defaultsOf(c fiber.Ctx) (defaults.Defaults, error) {
	args := c.Request().PostArgs()

	var problems []error

	one := func(name string) time.Duration {
		duration, err := time.ParseDuration(string(args.Peek(name)))

		problems = append(problems, err)

		return duration
	}

	many := func(name string) []time.Duration {
		values := args.PeekMulti(name)
		durations := make([]time.Duration, 0, len(values))

		for _, value := range values {
			duration, err := time.ParseDuration(string(value))

			problems = append(problems, err)
			durations = append(durations, duration)
		}

		return durations
	}

	chosen := defaults.Defaults{
		Overrides: defaults.Overrides{
			Presets: many(fieldPresets), Start: one(fieldStart), Longest: one(fieldLongest), HandAll: one(fieldHandAll),
		},
		Tokens: defaults.Tokens{
			Lifetimes: many(fieldLifetimes), Start: one(fieldLifetime), Warning: one(fieldWarning),
		},
		Changed: true,
	}

	if errors.Join(problems...) != nil {
		return defaults.Defaults{}, errBadDefaults
	}

	return chosen, nil
}

// fieldOf builds a select of one default.
//
// Parameters:
//   - name: the form field.
//   - label: names it.
//   - tip: says more about it, or is "".
//   - options: what it may be.
//   - value: the current choice.
//
// Returns:
//   - settingsUI.Field: the field.
func fieldOf(name, label, tip string, options []time.Duration, value time.Duration) settingsUI.Field {
	field := settingsUI.Field{
		Name: name, Label: label, Tip: tip, Value: value.String(), Options: make([]settingsUI.Option, 0, len(options)),
	}

	for _, option := range options {
		field.Options = append(field.Options, settingsUI.Option{Value: option.String(), Label: defaults.Label(option)})
	}

	return field
}

// pickOf builds a set of choices to offer.
//
// Parameters:
//   - name: the form field.
//   - label: names it.
//   - options: what may be offered.
//   - offered: what is offered now.
//
// Returns:
//   - settingsUI.Pick: the set.
func pickOf(name, label string, options, offered []time.Duration) settingsUI.Pick {
	pick := settingsUI.Pick{Name: name, Label: label, Choices: make([]settingsUI.Choice, 0, len(options))}

	for _, option := range options {
		pick.Choices = append(pick.Choices, settingsUI.Choice{
			Value: option.String(), Label: defaults.Label(option), Chosen: slices.Contains(offered, option),
		})
	}

	return pick
}
