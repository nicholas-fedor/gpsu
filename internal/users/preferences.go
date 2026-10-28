// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/theme"
)

// Preferences are how one user likes gpsu to look. Only they see them.
type Preferences struct {
	// Mode is light, dark, or system, or "" for the site's default.
	Mode theme.Mode `json:"mode"`

	// LightTheme is the theme of light pages, or "" for the site's default.
	LightTheme string `json:"lightTheme"`

	// DarkTheme is the theme of dark pages, or "" for the site's default.
	DarkTheme string `json:"darkTheme"`

	// Temperature is the unit temperatures show in.
	Temperature TemperatureUnit `json:"temperature"`

	// Clock is how times show.
	Clock Clock `json:"clock"`

	// TimeZone is an IANA time zone, or "" to follow the browser.
	TimeZone string `json:"timeZone"`

	// StartDashboard is the dashboard the Overview opens, or "" for the
	// built-in one of the last 24 hours.
	StartDashboard string `json:"startDashboard"`

	// DefaultRange is the range a new chart starts with.
	DefaultRange access.Range `json:"defaultRange"`

	// Live updates readings as they arrive.
	Live bool `json:"live"`
}

// TemperatureUnit is a unit of temperature.
type TemperatureUnit string

// Clock is how times show.
type Clock string

// Temperature units.
const (
	// Celsius is degrees Celsius.
	Celsius TemperatureUnit = "celsius"

	// Fahrenheit is degrees Fahrenheit.
	Fahrenheit TemperatureUnit = "fahrenheit"
)

// Clocks.
const (
	// Clock24 shows 24-hour times.
	Clock24 Clock = "24h"

	// Clock12 shows 12-hour times.
	Clock12 Clock = "12h"
)

// maxStartDashboard is the longest dashboard ID a preference may hold.
const maxStartDashboard = 64

// Fahrenheit conversion.
const (
	// fahrenheitScale is how many Fahrenheit degrees make one Celsius degree.
	fahrenheitScale = 9.0 / 5

	// fahrenheitOffset is the Fahrenheit temperature at 0 °C.
	fahrenheitOffset = 32
)

// DefaultPreferences returns the preferences of a user who never saved any.
//
// Returns:
//   - Preferences: the preferences.
func DefaultPreferences() Preferences {
	return Preferences{
		Mode: "", LightTheme: "", DarkTheme: "", Temperature: Celsius, Clock: Clock24, TimeZone: "", StartDashboard: "",
		DefaultRange: access.RangeDay, Live: true,
	}
}

// Preferences returns a user's preferences. A stored field that is missing
// or no longer valid keeps its default.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//
// Returns:
//   - Preferences: the preferences.
//   - error: a failed query.
func (s *Service) Preferences(ctx context.Context, subject string) (Preferences, error) {
	preferences := DefaultPreferences()

	value, err := s.cfg.Store.Preferences(ctx, subject)
	if errors.Is(err, store.ErrNotFound) {
		return preferences, nil
	}

	if err != nil {
		return Preferences{}, fmt.Errorf("users: %w", err)
	}

	err = json.Unmarshal([]byte(value), &preferences)
	if err == nil {
		err = preferences.validate()
	}

	if err != nil {
		s.cfg.Log.Warn(ctx, "Stored preferences are invalid, so the defaults apply", keyError, err)

		return DefaultPreferences(), nil
	}

	return preferences, nil
}

// SavePreferences replaces a user's preferences.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//   - preferences: the preferences.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem, or a failed
//     statement.
func (s *Service) SavePreferences(ctx context.Context, subject string, preferences Preferences) error {
	err := preferences.validate()
	if err != nil {
		return err
	}

	value, err := json.Marshal(preferences) //nolint:errchkjson // Preferences only holds strings and a boolean.
	if err != nil {
		return fmt.Errorf("users: encode preferences: %w", err)
	}

	err = s.cfg.Store.PutPreferences(ctx, subject, string(value), s.cfg.Now())
	if err != nil {
		return fmt.Errorf("users: %w", err)
	}

	return nil
}

// Celsius converts a temperature in the user's unit to Celsius.
//
// Parameters:
//   - value: the temperature in the user's unit.
//
// Returns:
//   - float64: the temperature in Celsius.
func (p *Preferences) Celsius(value float64) float64 {
	if p.Temperature == Fahrenheit {
		return (value - fahrenheitOffset) / fahrenheitScale
	}

	return value
}

// ClockTime formats a time of day on the user's clock.
//
// Parameters:
//   - at: the time, already in the user's time zone.
//
// Returns:
//   - string: the time such as "14:30" or "2:30 PM".
func (p *Preferences) ClockTime(at time.Time) string {
	if p.Clock == Clock12 {
		return at.Format("3:04 PM")
	}

	return at.Format("15:04")
}

// Degrees returns the user's temperature unit and the conversion to it.
//
// Returns:
//   - string: the unit, "°C" or "°F".
//   - func(float64) float64: converts a Celsius temperature to the unit.
func (p *Preferences) Degrees() (string, func(float64) float64) {
	if p.Temperature == Fahrenheit {
		return "°F", func(celsius float64) float64 { return celsius*fahrenheitScale + fahrenheitOffset }
	}

	return "°C", func(celsius float64) float64 { return celsius }
}

// Location returns the time zone the user sees times in. A user who follows
// the browser sees the server's zone. So does one whose zone does not load.
//
// Returns:
//   - *[time.Location]: the time zone.
func (p *Preferences) Location() *time.Location {
	if p.TimeZone == "" {
		return time.Local
	}

	location, err := time.LoadLocation(p.TimeZone)
	if err != nil {
		return time.Local
	}

	return location
}

// Themes returns the user's choice of themes.
//
// Returns:
//   - theme.Choice: the choice. An empty field means the site's default.
func (p *Preferences) Themes() theme.Choice {
	return theme.Choice{Mode: p.Mode, Light: p.LightTheme, Dark: p.DarkTheme}
}

// choiceError reports an unknown mode, temperature unit, or clock.
//
// Returns:
//   - error: [ErrInvalid] naming the first unknown choice, or nil.
func (p *Preferences) choiceError() error {
	themes := p.Themes()

	switch {
	case themes.Validate() != nil:
		return fmt.Errorf("%w: %w", ErrInvalid, themes.Validate())
	case p.Temperature != Celsius && p.Temperature != Fahrenheit:
		return refusal.Newf(ErrInvalid, "the temperature must be celsius or fahrenheit")
	case p.Clock != Clock24 && p.Clock != Clock12:
		return refusal.Newf(ErrInvalid, "the clock must be 24h or 12h")
	default:
		return nil
	}
}

// validate reports preferences gpsu cannot apply.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (p *Preferences) validate() error {
	err := p.choiceError()
	if err != nil {
		return err
	}

	switch {
	case !p.DefaultRange.Valid():
		return refusal.Newf(ErrInvalid, "unknown range %q", p.DefaultRange)
	case utf8.RuneCountInString(p.StartDashboard) > maxStartDashboard:
		return refusal.Newf(ErrInvalid, "the start dashboard is too long")
	}

	if p.TimeZone != "" {
		_, err = time.LoadLocation(p.TimeZone)
		if err != nil {
			return refusal.Newf(ErrInvalid, "unknown time zone %q", p.TimeZone)
		}
	}

	return nil
}
