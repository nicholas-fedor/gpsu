// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// Table layout.
const (
	// minWidth is a column's least width.
	minWidth = 0

	// tabWidth is a tab's width.
	tabWidth = 8

	// padding separates the columns.
	padding = 2
)

// header names the table's columns.
const header = "SERVER\tCONTROL\tCPU\tINLET\tFANS\tPOWER\tAGE"

// none fills a cell without a value.
const none = "-"

// Write writes a report as a table with one server to a row.
//
// Parameters:
//   - w: where the table goes.
//   - report: the report.
//
// Returns:
//   - error: a failure to write.
func Write(w io.Writer, report Report) error {
	table := tabwriter.NewWriter(w, minWidth, tabWidth, padding, ' ', 0)

	_, err := fmt.Fprintln(table, header)
	if err != nil {
		return fmt.Errorf("write status: %w", err)
	}

	for i := range report.Servers {
		_, err = fmt.Fprintln(table, row(&report.Servers[i], report.At))
		if err != nil {
			return fmt.Errorf("write status: %w", err)
		}
	}

	err = table.Flush()
	if err != nil {
		return fmt.Errorf("write status: %w", err)
	}

	return nil
}

// controlOf says who controls a server's fans. One example is "curve 12%".
//
// Parameters:
//   - server: the server.
//
// Returns:
//   - string: who controls them.
func controlOf(server *rest.ServerStatus) string {
	state := live.ControlOf(server.Server, server.Latest, server.Override)
	percent := strconv.FormatFloat(state.Percent, 'f', 0, 64) + "%"

	switch state.Controller {
	case live.ControllerUnreadable:
		return unreadOf(&state, percent)
	case live.ControllerFailed:
		return "command failed" + lastOf(&state, percent)
	case live.ControllerHandoffDue:
		return "passive, handoff failed"
	case live.ControllerPassive:
		return "passive"
	case live.ControllerOverride:
		return overrideOf(&state, percent)
	case live.ControllerIDRAC:
		return handedOff(state.Reason)
	case live.ControllerCurve:
		return "curve " + percent
	case live.ControllerMaximum:
		return "maximum " + percent + ", " + string(state.Reason)
	default:
		return "waiting"
	}
}

// handedOff names the iDRAC and why it has the fans.
//
// Parameters:
//   - reason: the governor's reason, or "".
//
// Returns:
//   - string: the state such as "iDRAC, read_failed".
func handedOff(reason control.Reason) string {
	if reason == "" {
		return "iDRAC"
	}

	return "iDRAC, " + string(reason)
}

// overrideOf names an override and when it ends.
//
// Parameters:
//   - state: who controls the fans.
//   - percent: the override's fan speed.
//
// Returns:
//   - string: the override such as "override 40% until 15:04".
func overrideOf(state *live.Control, percent string) string {
	until := " until " + state.Expires.Local().Format("15:04")

	if state.Override == control.OverrideAuto {
		return "override iDRAC" + until
	}

	return "override " + percent + until
}

// unreadOf says what runs the fans of a server without readings.
//
// Parameters:
//   - state: who controls the fans.
//   - percent: the fan speed gpsu last set.
//
// Returns:
//   - string: the state such as "no readings, iDRAC".
func unreadOf(state *live.Control, percent string) string {
	if !state.Unsettled {
		return "no readings, iDRAC"
	}

	return "no readings, handoff failed" + lastOf(state, percent)
}

// lastOf names what the fans were last set to.
//
// Parameters:
//   - state: who controls the fans.
//   - percent: the fan speed gpsu last set.
//
// Returns:
//   - string: a comma and the setting, or "" before any command took effect.
func lastOf(state *live.Control, percent string) string {
	switch state.Mode {
	case control.ModeManual:
		return ", last " + percent
	case control.ModeAuto:
		return ", last iDRAC"
	default:
		return ""
	}
}

// fansOf names the fans' mean speed.
//
// Parameters:
//   - sample: the latest sample.
//
// Returns:
//   - string: the speed such as "3600 rpm".
func fansOf(sample *live.Sample) string {
	if len(sample.Fans) == 0 {
		return none
	}

	var sum float64

	for _, fan := range sample.Fans {
		sum += fan.RPM
	}

	return strconv.FormatFloat(sum/float64(len(sample.Fans)), 'f', 0, 64) + " rpm"
}

// hottest names the hottest temperature of a role.
//
// Parameters:
//   - sample: the latest sample.
//   - role: the role such as the CPUs.
//
// Returns:
//   - string: the temperature such as "45 °C".
func hottest(sample *live.Sample, role control.Role) string {
	found := false

	var celsius float64

	for _, temperature := range sample.Temperatures {
		if temperature.Role == role && (!found || temperature.Celsius > celsius) {
			found, celsius = true, temperature.Celsius
		}
	}

	if !found {
		return none
	}

	return strconv.FormatFloat(celsius, 'f', 0, 64) + " °C"
}

// powerOf names the system power.
//
// Parameters:
//   - sample: the latest sample.
//
// Returns:
//   - string: the power such as "210 W".
func powerOf(sample *live.Sample) string {
	if sample.PowerWatts == nil {
		return none
	}

	return strconv.Itoa(int(*sample.PowerWatts)) + " W"
}

// row writes one server's row.
//
// Parameters:
//   - server: the server.
//   - at: when the report was read.
//
// Returns:
//   - string: the row with its cells separated by tabs.
func row(server *rest.ServerStatus, at time.Time) string {
	cells := []string{server.Server.Name, controlOf(server), none, none, none, none, none}

	if sample := server.Latest; sample != nil {
		cells[2], cells[3] = hottest(sample, control.RoleCPU), hottest(sample, control.RoleInlet)
		cells[4], cells[5] = fansOf(sample), powerOf(sample)
		cells[6] = at.Sub(sample.Time).Round(time.Second).String()
	}

	return strings.Join(cells, "\t")
}
