// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// sensorRows counts the sensor selector rows. They end the settings.
const sensorRows = 3

// Table layout.
const (
	// minWidth is a column's least width.
	minWidth = 0

	// tabWidth is a tab's width.
	tabWidth = 8

	// padding separates the columns.
	padding = 2
)

// WriteAdded says a server was added and whether it runs.
//
// Parameters:
//   - out: where it goes.
//   - server: the server.
//
// Returns:
//   - error: a failure to write.
func WriteAdded(out io.Writer, server *rest.ServerSettings) error {
	return writeLine(out, "Added "+server.Settings.Name+". "+stateSentence(server))
}

// WriteChanged says a server was changed and whether it runs.
//
// Parameters:
//   - out: where it goes.
//   - server: the server.
//
// Returns:
//   - error: a failure to write.
func WriteChanged(out io.Writer, server *rest.ServerSettings) error {
	return writeLine(out, "Changed "+server.Settings.Name+". "+stateSentence(server))
}

// WriteCheck writes what a test read from a server's BMC. The sensors gpsu
// reads show their role.
//
// Parameters:
//   - out: where it goes.
//   - check: what the test read.
//
// Returns:
//   - error: a failure to write.
func WriteCheck(out io.Writer, check *rest.ServerCheck) error {
	var text strings.Builder

	text.WriteString("BMC\t" + check.Address + "\n")
	text.WriteString("Firmware\t" + check.Firmware + "\n")
	text.WriteString("IPMI version\t" + check.IPMIVersion + "\n")

	if check.PowerWatts != nil {
		text.WriteString("Power\t" + strconv.Itoa(int(*check.PowerWatts)) + " W\n")
	}

	if check.PCIeCooling != nil {
		text.WriteString("PCIe cooling\t" + stateOf(check.PCIeCooling) + "\n")
	}

	text.WriteString("\nNUMBER\tNAME\tROLE\tREADING\n")

	for _, sensor := range check.Sensors {
		reading := "unavailable"
		if sensor.Valid {
			reading = strconv.FormatFloat(sensor.Value, 'f', -1, 64) + " " + sensor.Unit
		}

		fmt.Fprintf(&text, "0x%02X\t%s\t%s\t%s\n", sensor.Number, sensor.Name, roleLabel(sensor.Role),
			reading)
	}

	return writeTable(out, text.String())
}

// WriteList writes the servers as a table.
//
// Parameters:
//   - out: where it goes.
//   - servers: the servers.
//
// Returns:
//   - error: a failure to write.
func WriteList(out io.Writer, servers []rest.ServerSettings) error {
	if len(servers) == 0 {
		return writeLine(out, "gpsu has no servers. Add one with gpsu server add.")
	}

	var text strings.Builder

	text.WriteString("NAME\tHOST\tTEMPLATE\tMODE\tPASSWORD\tSTATE\n")

	for i := range servers {
		server := &servers[i]

		password := "seal key"
		if !server.Sealed {
			password = "vault"
		}

		text.WriteString(server.Settings.Name + "\t" + server.Settings.Host + "\t" + server.Settings.Template + "\t" +
			modeOf(&server.Settings) + "\t" + password + "\t" + stateLabel(server) + "\n")
	}

	return writeTable(out, text.String())
}

// WriteRemoved says a server was removed.
//
// Parameters:
//   - out: where it goes.
//   - name: the server's name.
//
// Returns:
//   - error: a failure to write.
func WriteRemoved(out io.Writer, name string) error {
	return writeLine(out, "Removed "+name+". The iDRAC controls its fans.")
}

// WriteSettings writes every setting of a server, one per row. Each row is
// named after the flag that sets it. A setting left at its default says so.
//
// Parameters:
//   - out: where it goes.
//   - server: the server.
//
// Returns:
//   - error: a failure to write.
func WriteSettings(out io.Writer, server *rest.ServerSettings) error {
	settings := &server.Settings
	mode := modeOf(settings)
	password := "encrypted with the seal key"

	if vault := settings.PasswordVault; vault != nil {
		ref := vault.Ref()

		password = "Vault " + ref.Mount + "/" + ref.Path + "#" + ref.Key
	}

	privilege := settings.Privilege
	if privilege == "" {
		privilege = "administrator (default)"
	}

	sensors, sensorsDefault := control.DefaultSensors(), " (default)"
	if settings.Sensors != nil {
		sensors, sensorsDefault = *settings.Sensors, ""
	}

	rows := [][2]string{
		{"name", settings.Name},
		{"state", stateLabel(server)},
		{"host", settings.Host},
		{"username", settings.Username},
		{"password", password},
		{"template", settings.Template},
		{"mode", mode},
		{"privilege", privilege},
		{"hysteresis", orDefault(settings.Hysteresis, "the template's", degrees)},
		{"interval", orDefault(settings.Interval, defaultDuration(config.DefaultInterval), util.FormatDuration)},
		{"timeout", orDefault(settings.Timeout, defaultDuration(config.DefaultTimeout), util.FormatDuration)},
		{"cipher-suites", suites(settings.CipherSuites)},
		{"pcie-cooling", coolingText(server)},
		{"anticipation", trialText(settings.Anticipation.Trial)},
		{"anticipation-ramp", orDefault(settings.Anticipation.Ramp, ramp(config.DefaultAnticipationRamp)+" (default)",
			ramp)},
		{"anticipation-lead", orDefault(settings.Anticipation.Lead, defaultDuration(config.DefaultAnticipationLead),
			util.FormatDuration)},
		{"inlet-hold", trialText(settings.InletHold.Trial)},
		{"inlet-hold-time", orDefault(settings.InletHold.Hold, defaultDuration(config.DefaultInletHold),
			util.FormatDuration)},
		{"cpu-sensor", selectors(sensors.CPUs) + sensorsDefault},
		{"inlet-sensor", selectorText(sensors.Inlet) + sensorsDefault},
		{"exhaust-sensor", selectorText(sensors.Exhaust) + sensorsDefault},
	}

	rows = slices.Insert(rows, len(rows)-sensorRows, limitRows(&settings.Limits)...)

	var text strings.Builder

	for _, row := range rows {
		text.WriteString(row[0] + "\t" + row[1] + "\n")
	}

	return writeTable(out, text.String())
}

// limitRows formats each hard limit as a row named after its flag.
//
// Parameters:
//   - limits: the server's limit overrides.
//
// Returns:
//   - [][2]string: the rows.
func limitRows(limits *config.LimitOverrides) [][2]string {
	defaults := config.DefaultLimits()

	return [][2]string{
		{"min-percent", orDefault(limits.MinPercent, percent(defaults.MinPercent)+" (default)", percent)},
		{"max-percent", orDefault(limits.MaxPercent, percent(defaults.MaxPercent)+" (default)", percent)},
		{"max-fall-per-minute", orDefault(limits.MaxFallPerMinute,
			percent(defaults.MaxFallPerMinute)+" (default)", percent)},
		{"reassert-every", orDefault(limits.ReassertEvery, defaultDuration(defaults.ReassertEvery),
			util.FormatDuration)},
		{"handoff-hold", orDefault(limits.HandoffHold, defaultDuration(defaults.HandoffHold), util.FormatDuration)},
		{"handoff-after", orDefault(limits.HandoffAfter, defaultDuration(defaults.HandoffAfter), util.FormatDuration)},
		{"return-margin", orDefault(limits.ReturnMargin, degrees(defaults.ReturnMargin)+" (default)", degrees)},
	}
}

// ramp formats anticipation's ramp.
//
// Parameters:
//   - value: the points for each 10 W.
//
// Returns:
//   - string: the ramp such as "4 points per 10 W".
func ramp(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64) + " points per 10 W"
}

// trialText names how a trial runs. An empty trial is off by default.
//
// Parameters:
//   - trial: the stored trial.
//
// Returns:
//   - string: the trial such as "record" or "off (default)".
func trialText(trial string) string {
	if trial == "" {
		return string(control.TrialOff) + " (default)"
	}

	return trial
}

// degrees formats a temperature difference.
//
// Parameters:
//   - value: the degrees.
//
// Returns:
//   - string: the degrees such as "1 °C".
func degrees(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64) + " °C"
}

// defaultDuration formats a duration that is a setting's default.
//
// Parameters:
//   - value: the default.
//
// Returns:
//   - string: the default such as "5s (default)".
func defaultDuration(value time.Duration) string {
	return util.FormatDuration(value) + " (default)"
}

// orDefault formats a setting, or says what its default is.
//
// Parameters:
//   - value: the setting, or nil for its default.
//   - fallback: what to show for the default.
//   - format: formats a set value.
//
// Returns:
//   - string: the setting.
func orDefault[T any](value *T, fallback string, format func(T) string) string {
	if value == nil {
		return fallback
	}

	return format(*value)
}

// modeOf names a server's fan control mode.
//
// Parameters:
//   - settings: the server's settings.
//
// Returns:
//   - string: "active" or "passive".
func modeOf(settings *config.Server) string {
	if settings.Passive {
		return "passive"
	}

	return "active"
}

// percent formats a fan speed in percent.
//
// Parameters:
//   - value: the percent.
//
// Returns:
//   - string: the percent such as "10%".
func percent(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64) + "%"
}

// selectorText formats a selector.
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

// selectors formats the CPU selectors. Each one is its own --cpu-sensor.
//
// Parameters:
//   - list: the selectors.
//
// Returns:
//   - string: the selectors joined by " · ".
func selectors(list []control.Selector) string {
	texts := make([]string, 0, len(list))
	for _, selector := range list {
		texts = append(texts, selectorText(selector))
	}

	return strings.Join(texts, " · ")
}

// suites formats the cipher suites.
//
// Parameters:
//   - list: the suites, or nil for the default.
//
// Returns:
//   - string: the suites such as "17,3 (default)".
func suites(list []uint8) string {
	if list == nil {
		return config.DefaultCipherSuites + " (default)"
	}

	texts := make([]string, 0, len(list))
	for _, suite := range list {
		texts = append(texts, strconv.Itoa(int(suite)))
	}

	return strings.Join(texts, ",")
}

// roleLabel names a sensor's role for the table.
//
// Parameters:
//   - role: the role, or "".
//
// Returns:
//   - string: the role, or "-" for a sensor gpsu does not read.
func roleLabel(role string) string {
	if role == "" {
		return "-"
	}

	return role
}

// stateLabel says whether a server runs for the table.
//
// Parameters:
//   - server: the server.
//
// Returns:
//   - string: "running" or "stopped", with any problem.
func stateLabel(server *rest.ServerSettings) string {
	state := "stopped"
	if server.Running {
		state = "running"
	}

	if server.Problem != "" {
		state += ": " + server.Problem
	}

	return state
}

// stateSentence says whether a server runs.
//
// Parameters:
//   - server: the server.
//
// Returns:
//   - string: the sentence.
func stateSentence(server *rest.ServerSettings) string {
	if server.Running {
		return "Fan control runs."
	}

	if server.Problem != "" {
		return "Fan control didn't start. " + server.Problem
	}

	return "Fan control isn't running."
}

// writeLine writes one line.
//
// Parameters:
//   - out: where it goes.
//   - line: the line without its ending.
//
// Returns:
//   - error: a failure to write.
func writeLine(out io.Writer, line string) error {
	_, err := io.WriteString(out, line+"\n")
	if err != nil {
		return fmt.Errorf("write: %w", err)
	}

	return nil
}

// writeTable writes text whose cells are separated by tabs. It lines the
// cells up.
//
// Parameters:
//   - out: where it goes.
//   - text: the text.
//
// Returns:
//   - error: a failure to write.
func writeTable(out io.Writer, text string) error {
	table := tabwriter.NewWriter(out, minWidth, tabWidth, padding, ' ', 0)

	_, err := io.WriteString(table, text)
	if err == nil {
		err = table.Flush()
	}

	if err != nil {
		return fmt.Errorf("write: %w", err)
	}

	return nil
}

// coolingText writes a server's PCIe cooling setting. It adds what the
// iDRAC has when the server's controller read it.
//
// Parameters:
//   - server: the server.
//
// Returns:
//   - string: the setting.
func coolingText(server *rest.ServerSettings) string {
	cooling := server.Settings.PCIeCooling
	if cooling == "" {
		cooling = "unchanged (default)"
	}

	if server.PCIeCooling != nil {
		cooling += " · current: " + stateOf(server.PCIeCooling)
	}

	return cooling
}

// stateOf names the state of the PCIe cooling response.
//
// Parameters:
//   - state: the state. It is not nil.
//
// Returns:
//   - string: "enabled" or "disabled".
func stateOf(state *bool) string {
	if *state {
		return string(control.PCIeEnabled)
	}

	return string(control.PCIeDisabled)
}
