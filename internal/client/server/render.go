// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"go.yaml.in/yaml/v4"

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

		mode, password := "control", "sealed"
		if server.Settings.Observe {
			mode = "observe"
		}

		if !server.Sealed {
			password = "vault"
		}

		text.WriteString(server.Settings.Name + "\t" + server.Settings.Host + "\t" + server.Settings.Template + "\t" +
			mode + "\t" + password + "\t" + stateLabel(server) + "\n")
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

// WriteSettings writes a server's settings as YAML. The edit command's
// --file reads them back.
//
// Parameters:
//   - out: where it goes.
//   - server: the server.
//
// Returns:
//   - error: a failure to encode or write.
func WriteSettings(out io.Writer, server *rest.ServerSettings) error {
	data, err := yaml.Marshal(server.Settings)
	if err != nil {
		return fmt.Errorf("encode the settings: %w", err)
	}

	_, err = out.Write(data)
	if err != nil {
		return fmt.Errorf("write: %w", err)
	}

	return nil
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
//   - string: "running", or "stopped" with why.
func stateLabel(server *rest.ServerSettings) string {
	if server.Running {
		return "running"
	}

	if server.Problem != "" {
		return "stopped: " + server.Problem
	}

	return "stopped"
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
		return "Its controller runs."
	}

	if server.Problem != "" {
		return "Its controller did not start: " + server.Problem
	}

	return "Its controller does not run."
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
