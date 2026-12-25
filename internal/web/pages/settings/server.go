// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// Sensor modes the form sends. Any other keeps the server's selectors.
const (
	// sensorsDefault returns them to the defaults.
	sensorsDefault = "default"

	// sensorsPicked names each sensor a role was picked for by number.
	sensorsPicked = "picked"
)

// sensorFields counts the fields of a sensor the form carries: its number,
// its name, and its reading.
const sensorFields = 3

// defaultSensorText says which sensors the defaults read.
const defaultSensorText = "gpsu reads every CPU sensor plus Inlet Temp and Exhaust Temp by default."

// privileges are the privilege levels a server can log in with.
var privileges = []settingsUI.Option{
	{Value: "user", Label: "User"},
	{Value: "operator", Label: "Operator"},
	{Value: "administrator", Label: "Administrator"},
}

// pcieChoices are what to do with the iDRAC's cooling response to
// third-party PCIe cards.
var pcieChoices = []settingsUI.Option{
	{Value: string(control.PCIeUnchanged), Label: "Don't change"},
	{Value: string(control.PCIeEnabled), Label: "Enabled"},
	{Value: string(control.PCIeDisabled), Label: "Disabled"},
}

// createServer adds a server from the form.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to write or redirect.
func (s *Page) createServer(c fiber.Ctx) error {
	name := strings.TrimSpace(c.FormValue("name"))
	form := newServerForm(s.deps.Servers.SealKey())
	postedForm(c, &form)

	form.Name = name

	settings, password, problem := serverSettingsOf(c, name, nil)
	if problem == "" {
		change := inventory.Change{Password: password, Settings: settings}

		_, err := s.deps.Servers.Create(c.Context(), adminOf(c), &change)
		if err == nil {
			return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/servers?done=added")
		}

		problem, err = changeProblem(err)
		if err != nil {
			return err
		}
	}

	form.Error = problem

	return s.drawServerForm(c, fiber.StatusBadRequest, &form)
}

// drawServerForm writes the page that adds a server or changes one.
//
// Parameters:
//   - c: the request.
//   - status: the response's status code.
//   - form: the form's values.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) drawServerForm(c fiber.Ctx, status int, form *settingsUI.ServerForm) error {
	view, err := s.deps.Frame.Page(c, "Settings", "settings")
	if err != nil {
		return err
	}

	form.CSRFToken, form.Tabs, form.Privileges = view.Shell.CSRFToken, tabsOf("servers"), privileges
	form.PCIeChoices = pcieChoices
	form.Defaults = settingsUI.ServerDefaults{
		CipherSuites: config.DefaultCipherSuites, Timeout: util.FormatDuration(config.DefaultTimeout),
		Interval:         util.FormatDuration(config.DefaultInterval),
		AnticipationRamp: numberText(config.DefaultAnticipationRamp),
		AnticipationLead: util.FormatDuration(config.DefaultAnticipationLead),
		InletHoldTime:    util.FormatDuration(config.DefaultInletHold),
	}

	for _, name := range control.TemplateNames() {
		form.Templates = append(form.Templates, settingsUI.Option{Value: name, Label: name})
	}

	c.Status(status)

	return frame.Render(c, view.Shell, settingsUI.ServerPage(*form))
}

// readSensors draws the form again without saving. Its "use" field picks
// what changes. "read" reads the sensors to pick roles from. "defaults"
// returns the sensors to the defaults once the form is saved.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a server gpsu does not have, a failed query, or a
//     failure to write.
func (s *Page) readSensors(c fiber.Ctx) error {
	server, err := s.deps.Servers.Get(c.Context(), c.Params("name"))
	if errors.Is(err, inventory.ErrUnknown) {
		return fiber.ErrNotFound
	}

	if err != nil {
		return fmt.Errorf("read server: %w", err)
	}

	form := savedForm(server.Settings.Name)
	postedForm(c, &form)

	form.Sealed, form.Running = server.Sealed, server.Running

	if c.FormValue("use") == "defaults" {
		form.Sensors, form.ResetSensors, form.SensorText = nil, true, defaultSensorText+" Save to use them."

		return s.drawServerForm(c, fiber.StatusOK, &form)
	}

	check, err := s.deps.Servers.Test(c.Context(), adminOf(c), server.Settings.Name)
	if err != nil {
		problem, failure := changeProblem(err)
		if failure != nil {
			return failure
		}

		form.Error = problem

		return s.drawServerForm(c, fiber.StatusBadGateway, &form)
	}

	form.Sensors, form.ResetSensors = choicesOf(&check), false

	return s.drawServerForm(c, fiber.StatusOK, &form)
}

// saveServer changes a server from the form.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a server gpsu does not have, a failed statement, or a
//     failure to write or redirect.
func (s *Page) saveServer(c fiber.Ctx) error {
	existing, err := s.deps.Servers.Get(c.Context(), c.Params("name"))
	if errors.Is(err, inventory.ErrUnknown) {
		return fiber.ErrNotFound
	}

	if err != nil {
		return fmt.Errorf("read server: %w", err)
	}

	name := existing.Settings.Name
	form := savedForm(name)
	postedForm(c, &form)

	form.Sealed, form.Running = existing.Sealed, existing.Running

	settings, password, problem := serverSettingsOf(c, name, existing.Settings.Sensors)
	if problem == "" {
		_, err = s.deps.Servers.Update(c.Context(), adminOf(c), name,
			&inventory.Change{Password: password, Settings: settings})
		if err == nil {
			return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/servers?done=changed")
		}

		if errors.Is(err, inventory.ErrNotHandedBack) {
			return s.drawServers(c, fiber.StatusOK, "", refusal.Sentence(err), nil)
		}

		problem, err = changeProblem(err)
		if err != nil {
			return err
		}
	}

	form.Error = problem

	return s.drawServerForm(c, fiber.StatusBadRequest, &form)
}

// showServer draws the page that changes a server.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a server gpsu does not have, a failed query, or a
//     failure to write.
func (s *Page) showServer(c fiber.Ctx) error {
	server, err := s.deps.Servers.Get(c.Context(), c.Params("name"))
	if errors.Is(err, inventory.ErrUnknown) {
		return fiber.ErrNotFound
	}

	if err != nil {
		return fmt.Errorf("read server: %w", err)
	}

	form := storedForm(&server)

	return s.drawServerForm(c, fiber.StatusOK, &form)
}

// changeProblem maps a server change's failure to a reason for the form.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - string: the reason for a change gpsu refused.
//   - error: err for any other failure.
func changeProblem(err error) (string, error) {
	for _, kind := range []error{
		inventory.ErrInvalid, inventory.ErrPassword, inventory.ErrExists, inventory.ErrNotRunning, inventory.ErrTest,
	} {
		if sentence := refusal.Sentence(err); sentence != "" && errors.Is(err, kind) {
			return sentence, nil
		}
	}

	return "", fmt.Errorf("change server: %w", err)
}

// choicesOf returns the temperature sensors a test read with the role each
// has now.
//
// Parameters:
//   - check: what the test read.
//
// Returns:
//   - []settingsUI.SensorChoice: the sensors in repository order.
func choicesOf(check *inventory.Check) []settingsUI.SensorChoice {
	choices := []settingsUI.SensorChoice{}

	for i := range check.Report.Sensors {
		sensor := &check.Report.Sensors[i]
		if sensor.Type != sdr.SensorTemperature {
			continue
		}

		choices = append(choices, settingsUI.SensorChoice{
			Number: fmt.Sprintf("0x%02X", sensor.Number), Name: sensor.Name, Reading: readingOf(sensor),
			Role: string(check.Roles[i]),
		})
	}

	return choices
}

// blankForm returns a form with nothing filled in.
//
// Returns:
//   - settingsUI.ServerForm: the form.
func blankForm() settingsUI.ServerForm {
	return settingsUI.ServerForm{
		Notice: "", Error: "", CSRFToken: "", Name: "", Banner: "", BannerDetail: "", Host: "", Username: "",
		PasswordVault: "", Privilege: "administrator", PCIeCooling: "", PCIeNow: "", PCIeChoices: nil,
		CipherSuites: "", Timeout: "", Template: "", Hysteresis: "", Anticipation: "", AnticipationRamp: "",
		AnticipationLead: "", InletHold: "", InletHoldTime: "",
		Interval: "", SensorText: defaultSensorText, Defaults: settingsUI.ServerDefaults{},
		Tabs: nil, Templates: nil, Privileges: nil, Limits: hardLimitsOf(&config.LimitOverrides{}), Sensors: nil,
		New: false, Sealed: false, Passive: false, Running: false, ResetSensors: false,
	}
}

// newServerForm returns the form that adds a server.
//
// Parameters:
//   - sealKey: the seal key's ID, or "" without one.
//
// Returns:
//   - settingsUI.ServerForm: the form.
func newServerForm(sealKey string) settingsUI.ServerForm {
	form := blankForm()

	form.New, form.Banner = true, "Fan control starts when you add the server."
	form.BannerDetail = "No seal key is configured. Store this server's password in Vault."
	form.SensorText = defaultSensorText + " Once the server runs, you can read its sensors and pick others."

	if sealKey != "" {
		form.BannerDetail = "Its password is encrypted with seal key " + sealKey + "."
	}

	return form
}

// postedForm fills a form with what an admin sent. A change gpsu refuses
// then shows the values the admin typed.
//
// Parameters:
//   - c: the request.
//   - form: the form to fill.
func postedForm(c fiber.Ctx, form *settingsUI.ServerForm) {
	form.Host, form.Username = c.FormValue("host"), c.FormValue("username")
	form.PasswordVault, form.Privilege = c.FormValue("passwordVault"), c.FormValue("privilege")
	form.CipherSuites, form.Timeout = c.FormValue("cipherSuites"), c.FormValue("timeout")
	form.Template, form.Hysteresis = c.FormValue("template"), c.FormValue("hysteresis")
	form.Interval, form.Passive = c.FormValue("interval"), c.FormValue("mode") == "passive"
	form.PCIeCooling = c.FormValue("pcieCooling")
	form.Anticipation, form.InletHold = c.FormValue("anticipation"), c.FormValue("inletHold")
	form.AnticipationRamp, form.AnticipationLead = c.FormValue("anticipationRamp"), c.FormValue("anticipationLead")
	form.InletHoldTime = c.FormValue("inletHoldTime")

	for i := range form.Limits {
		form.Limits[i].Value = c.FormValue(form.Limits[i].Key)
	}

	switch c.FormValue("sensors") {
	case sensorsPicked:
		form.Sensors = postedChoices(c)
	case sensorsDefault:
		form.ResetSensors, form.SensorText = true, defaultSensorText+" Save to use them."
	default:
		if !form.New {
			form.SensorText = "gpsu keeps reading the same sensors. Read the sensors to pick others."
		}
	}
}

// postedChoices returns the sensors a form carried with the role picked for
// each.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - []settingsUI.SensorChoice: the sensors.
func postedChoices(c fiber.Ctx) []settingsUI.SensorChoice {
	choices := []settingsUI.SensorChoice{}

	for _, raw := range c.Request().PostArgs().PeekMulti("sensor") {
		parts := strings.SplitN(string(raw), "|", sensorFields)
		if len(parts) != sensorFields {
			continue
		}

		choices = append(choices, settingsUI.SensorChoice{
			Number: parts[0], Name: parts[1], Reading: parts[2], Role: c.FormValue("role-" + parts[0]),
		})
	}

	return choices
}

// savedForm returns the form for a stored server with its banner.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - settingsUI.ServerForm: the form.
func savedForm(name string) settingsUI.ServerForm {
	form := blankForm()

	form.Name, form.Banner = name, name
	form.BannerDetail = "Saving restarts fan control. The iDRAC controls the fans for a moment."

	return form
}

// storedForm returns the form for a stored server.
//
// Parameters:
//   - server: the server.
//
// Returns:
//   - settingsUI.ServerForm: the form.
func storedForm(server *inventory.Server) settingsUI.ServerForm {
	settings := &server.Settings
	form := savedForm(settings.Name)

	form.Host, form.Username, form.Template = settings.Host, settings.Username, settings.Template
	form.Privilege, form.Passive = strings.ToLower(settings.Privilege), settings.Passive
	form.PCIeCooling = settings.PCIeCooling

	if server.PCIeCooling != nil {
		form.PCIeNow = "Disabled"
		if *server.PCIeCooling {
			form.PCIeNow = "Enabled"
		}
	}

	form.Sealed, form.Running, form.Limits = server.Sealed, server.Running, hardLimitsOf(&settings.Limits)
	form.SensorText = sensorTextOf(settings.Sensors)
	form.CipherSuites, form.Timeout = suitesText(settings.CipherSuites), durationText(settings.Timeout)
	form.Interval = durationText(settings.Interval)

	if form.Privilege == "" {
		form.Privilege = "administrator"
	}

	if settings.PasswordVault != nil {
		form.PasswordVault = settings.PasswordVault.String()
	}

	if settings.Hysteresis != nil {
		form.Hysteresis = numberText(*settings.Hysteresis)
	}

	form.Anticipation, form.InletHold = settings.Anticipation.Trial, settings.InletHold.Trial
	form.AnticipationLead = durationText(settings.Anticipation.Lead)
	form.InletHoldTime = durationText(settings.InletHold.Hold)

	if settings.Anticipation.Ramp != nil {
		form.AnticipationRamp = numberText(*settings.Anticipation.Ramp)
	}

	return form
}

// sensorTextOf says which sensors gpsu reads.
//
// Parameters:
//   - sensors: the server's selectors, or nil for the defaults.
//
// Returns:
//   - string: the sentence.
func sensorTextOf(sensors *control.Sensors) string {
	if sensors == nil {
		return defaultSensorText
	}

	cpus := make([]string, 0, len(sensors.CPUs))
	for _, selector := range sensors.CPUs {
		cpus = append(cpus, selector.String())
	}

	text := "CPUs: " + strings.Join(cpus, " · ") + ". Inlet: " + selectorText(sensors.Inlet) + ". Exhaust: " +
		selectorText(sensors.Exhaust) + "."

	return text
}

// selectorText names a selector.
//
// Parameters:
//   - selector: the selector.
//
// Returns:
//   - string: the selector, or "none" for one that reads nothing.
func selectorText(selector control.Selector) string {
	if selector.IsZero() {
		return "none"
	}

	return selector.String()
}
