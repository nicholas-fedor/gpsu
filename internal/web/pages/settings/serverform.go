// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/util"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// limitField is one hard limit on the form.
type limitField struct {
	// number points at a limit in percent or degrees, or is nil.
	number func(overrides *config.LimitOverrides) **float64

	// duration points at a limit in time, or is nil.
	duration func(overrides *config.LimitOverrides) **time.Duration

	// key names its form field.
	key string

	// label names it.
	label string

	// unit is its unit.
	unit string
}

// Sensor roles the form sends.
const (
	// roleCPU is a processor temperature.
	roleCPU = "cpu"

	// roleInlet is the inlet temperature.
	roleInlet = "inlet"

	// roleExhaust is the exhaust temperature.
	roleExhaust = "exhaust"
)

// limitFields are the hard limits in the order the form shows them.
var limitFields = []limitField{
	{
		key: "minPercent", label: "Minimum fan speed", unit: "%",
		number: func(o *config.LimitOverrides) **float64 { return &o.MinPercent }, duration: nil,
	},
	{
		key: "maxPercent", label: "Maximum fan speed", unit: "%",
		number: func(o *config.LimitOverrides) **float64 { return &o.MaxPercent }, duration: nil,
	},
	{
		key: "maxFallPerMinute", label: "Maximum slowdown per minute", unit: "%",
		number: func(o *config.LimitOverrides) **float64 { return &o.MaxFallPerMinute }, duration: nil,
	},
	{
		key: "reassertEvery", label: "Resend speed every", unit: "",
		duration: func(o *config.LimitOverrides) **time.Duration { return &o.ReassertEvery }, number: nil,
	},
	{
		key: "handoffHold", label: "Minimum handoff time", unit: "",
		duration: func(o *config.LimitOverrides) **time.Duration { return &o.HandoffHold }, number: nil,
	},
	{
		key: "handoffAfter", label: "Time at maximum before handoff", unit: "",
		duration: func(o *config.LimitOverrides) **time.Duration { return &o.HandoffAfter }, number: nil,
	},
	{
		key: "returnMargin", label: "Resume margin", unit: "°C",
		number: func(o *config.LimitOverrides) **float64 { return &o.ReturnMargin }, duration: nil,
	},
}

// Form errors. Each one reads as the end of a sentence about its field.
var (
	// errNoCPU reports picked sensors without a processor temperature.
	errNoCPU = errors.New("pick at least one CPU sensor")

	// errNotDuration reports a value that is not a duration.
	errNotDuration = errors.New("is not a duration such as 5s or 2m")

	// errNotNumber reports a value that is not a number.
	errNotNumber = errors.New("is not a number")

	// errNotSuites reports a value that is not a list of cipher suites.
	errNotSuites = errors.New("is not a list such as 17,3")

	// errNotVaultKey reports a value that is not a key in Vault.
	errNotVaultKey = errors.New("is not mount:path#key")
)

// serverSettingsOf reads a server's settings from the form.
//
// Parameters:
//   - c: the request.
//   - name: the server's name.
//   - current: the server's sensor selectors, or nil for the defaults. The
//     form keeps them unless it picks others.
//
// Returns:
//   - config.Server: the settings.
//   - secret.Secret: the typed password, or "".
//   - string: why the form does not read, or "".
func serverSettingsOf(c fiber.Ctx, name string, current *control.Sensors) (config.Server, secret.Secret, string) {
	settings := config.Server{
		Limits: config.LimitOverrides{}, Timeout: nil, Sensors: current, Interval: nil, Hysteresis: nil,
		PasswordVault: nil, Name: name, Host: strings.TrimSpace(c.FormValue("host")),
		Username: strings.TrimSpace(c.FormValue("username")), Template: c.FormValue("template"),
		Privilege: c.FormValue("privilege"), CipherSuites: nil, Passive: c.FormValue("mode") == "passive",
		PCIeCooling:  c.FormValue("pcieCooling"),
		Anticipation: config.AnticipationSettings{Ramp: nil, Lead: nil, Trial: c.FormValue("anticipation")},
		InletHold:    config.InletHoldSettings{Hold: nil, Trial: c.FormValue("inletHold")},
	}

	err := errors.Join(
		readVault(c, &settings), readSuites(c, &settings), readDuration(c, "timeout", "Timeout", &settings.Timeout),
		readDuration(c, "interval", "Interval", &settings.Interval),
		readNumber(c, "hysteresis", "Hysteresis", &settings.Hysteresis), readLimits(c, &settings.Limits),
		readSensors(c, &settings), readNumber(c, "anticipationRamp", "Ramp", &settings.Anticipation.Ramp),
		readDuration(c, "anticipationLead", "Lead time", &settings.Anticipation.Lead),
		readDuration(c, "inletHoldTime", "Hold time", &settings.InletHold.Hold),
	)
	if err != nil {
		return config.Server{}, "", sentences(err)
	}

	return settings, secret.Secret(c.FormValue("password")), ""
}

// readDuration reads one duration field. An empty field is the default.
//
// Parameters:
//   - c: the request.
//   - key: the field's name.
//   - label: names it in an error.
//   - target: where it goes.
//
// Returns:
//   - error: a value that is not a duration.
func readDuration(c fiber.Ctx, key, label string, target **time.Duration) error {
	text := strings.TrimSpace(c.FormValue(key))
	if text == "" {
		return nil
	}

	value, err := time.ParseDuration(text)
	if err != nil {
		return fmt.Errorf("%s %q %w", lower(label), text, errNotDuration)
	}

	*target = &value

	return nil
}

// readLimits reads the hard limit fields.
//
// Parameters:
//   - c: the request.
//   - overrides: where they go.
//
// Returns:
//   - error: the values that do not read.
func readLimits(c fiber.Ctx, overrides *config.LimitOverrides) error {
	var errs []error

	for _, field := range limitFields {
		if field.duration != nil {
			errs = append(errs, readDuration(c, field.key, field.label, field.duration(overrides)))
		} else {
			errs = append(errs, readNumber(c, field.key, field.label, field.number(overrides)))
		}
	}

	return errors.Join(errs...)
}

// readNumber reads one number field. An empty field is the default.
//
// Parameters:
//   - c: the request.
//   - key: the field's name.
//   - label: names it in an error.
//   - target: where it goes.
//
// Returns:
//   - error: a value that is not a number.
func readNumber(c fiber.Ctx, key, label string, target **float64) error {
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(c.FormValue(key)), "%"))
	if text == "" {
		return nil
	}

	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return fmt.Errorf("%s %q %w", lower(label), text, errNotNumber)
	}

	*target = &value

	return nil
}

// readSensors reads the sensor fields. Picked roles name each sensor by
// number.
//
// Parameters:
//   - c: the request.
//   - settings: where they go.
//
// Returns:
//   - error: picked roles without a CPU.
func readSensors(c fiber.Ctx, settings *config.Server) error {
	switch c.FormValue("sensors") {
	case sensorsDefault:
		settings.Sensors = nil
	case sensorsPicked:
		picked := pickedSensors(postedChoices(c))
		if len(picked.CPUs) == 0 {
			return errNoCPU
		}

		settings.Sensors = picked
	default:
	}

	return nil
}

// pickedSensors names each sensor a role was picked for by number.
//
// Parameters:
//   - choices: the sensors and their roles.
//
// Returns:
//   - *control.Sensors: the selectors. A role nothing was picked for reads
//     no sensor.
func pickedSensors(choices []settingsUI.SensorChoice) *control.Sensors {
	picked := &control.Sensors{CPUs: nil, Inlet: control.Selector{}, Exhaust: control.Selector{}}

	for _, choice := range choices {
		number, err := strconv.ParseUint(choice.Number, 0, 8)
		if err != nil {
			continue
		}

		selector := control.Selector{Number: new(uint8(number)), Entity: nil, Instance: nil, Name: ""}

		switch choice.Role {
		case roleCPU:
			picked.CPUs = append(picked.CPUs, selector)
		case roleInlet:
			picked.Inlet = selector
		case roleExhaust:
			picked.Exhaust = selector
		default:
		}
	}

	return picked
}

// readSuites reads the cipher suites field. An empty field is the default.
//
// Parameters:
//   - c: the request.
//   - settings: where they go.
//
// Returns:
//   - error: a list that does not read.
func readSuites(c fiber.Ctx, settings *config.Server) error {
	text := strings.TrimSpace(c.FormValue("cipherSuites"))
	if text == "" {
		return nil
	}

	suites, err := config.ParseCipherSuites(text)
	if err != nil {
		return fmt.Errorf("cipher suites %q %w", text, errNotSuites)
	}

	settings.CipherSuites = suites

	return nil
}

// readVault reads the password in Vault field. An empty field is a sealed
// password.
//
// Parameters:
//   - c: the request.
//   - settings: where it goes.
//
// Returns:
//   - error: a key that does not read.
func readVault(c fiber.Ctx, settings *config.Server) error {
	text := strings.TrimSpace(c.FormValue("passwordVault"))
	if text == "" {
		return nil
	}

	key, err := config.ParseVaultSecret(text)
	if err != nil {
		return fmt.Errorf("password in Vault %q %w", text, errNotVaultKey)
	}

	settings.PasswordVault = key

	return nil
}

// lower starts a label with a lowercase letter for the middle of a sentence.
//
// Parameters:
//   - label: the label.
//
// Returns:
//   - string: the label.
func lower(label string) string {
	return strings.ToLower(label[:1]) + label[1:]
}

// sentences turns the errors a form gave into sentences for the page. Each
// line of a joined error becomes its own sentence.
//
// Parameters:
//   - err: the errors.
//
// Returns:
//   - string: the sentences.
func sentences(err error) string {
	lines := strings.Split(err.Error(), "\n")
	for i, line := range lines {
		lines[i] = strings.ToUpper(line[:1]) + line[1:] + "."
	}

	return strings.Join(lines, " ")
}

// durationText writes a duration setting for its field.
//
// Parameters:
//   - value: the setting, or nil for its default.
//
// Returns:
//   - string: the duration, or "".
func durationText(value *time.Duration) string {
	if value == nil {
		return ""
	}

	return util.FormatDuration(*value)
}

// hardLimitsOf returns the hard limits for the form.
//
// Parameters:
//   - overrides: the server's overrides.
//
// Returns:
//   - []settingsUI.LimitField: the limits in order.
func hardLimitsOf(overrides *config.LimitOverrides) []settingsUI.LimitField {
	defaults := config.DefaultLimits()
	fallback := config.LimitOverrides{
		ReassertEvery: &defaults.ReassertEvery, HandoffHold: &defaults.HandoffHold,
		HandoffAfter: &defaults.HandoffAfter, MinPercent: &defaults.MinPercent, MaxPercent: &defaults.MaxPercent,
		MaxFallPerMinute: &defaults.MaxFallPerMinute, ReturnMargin: &defaults.ReturnMargin,
	}

	fields := make([]settingsUI.LimitField, 0, len(limitFields))

	for _, field := range limitFields {
		shown := settingsUI.LimitField{Key: field.key, Label: field.label, Value: "", Default: "", Unit: field.unit}

		if field.duration != nil {
			shown.Value = durationText(*field.duration(overrides))
			shown.Default = durationText(*field.duration(&fallback))
		} else {
			if value := *field.number(overrides); value != nil {
				shown.Value = numberText(*value)
			}

			shown.Default = numberText(**field.number(&fallback))
		}

		fields = append(fields, shown)
	}

	return fields
}

// numberText writes a number for its field.
//
// Parameters:
//   - value: the number.
//
// Returns:
//   - string: the number without trailing zeros.
func numberText(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// suitesText writes the cipher suites for their field.
//
// Parameters:
//   - suites: the suites, or nil for the default.
//
// Returns:
//   - string: the suites such as "17,3", or "".
func suitesText(suites []uint8) string {
	texts := make([]string, 0, len(suites))
	for _, suite := range suites {
		texts = append(texts, strconv.Itoa(int(suite)))
	}

	return strings.Join(texts, ",")
}
