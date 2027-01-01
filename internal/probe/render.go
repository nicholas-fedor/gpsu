// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package probe

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
)

// tabPadding is the space between columns.
const tabPadding = 2

// manufacturers names the IANA enterprise numbers gpsu knows.
var manufacturers = map[uint32]string{
	ipmi.ManufacturerDell: "Dell Inc.",
}

// Write renders a report and writes it.
//
// Parameters:
//   - out: the stream to write to.
//   - report: the probe report.
//
// Returns:
//   - error: a failure to write.
func Write(out io.Writer, report Report) error {
	_, err := io.WriteString(out, Render(report))
	if err != nil {
		return fmt.Errorf("write probe report: %w", err)
	}

	return nil
}

// Render formats a report as aligned label and value lines. The sensor table
// follows them.
//
// Parameters:
//   - report: the probe report.
//
// Returns:
//   - string: the rendered report.
func Render(report Report) string {
	var out strings.Builder

	table := tabwriter.NewWriter(&out, 0, 0, tabPadding, ' ', 0)
	device := report.Device

	manufacturer := strconv.FormatUint(uint64(device.ManufacturerID), 10)
	if name, ok := manufacturers[device.ManufacturerID]; ok {
		manufacturer = fmt.Sprintf("%s (%d)", name, device.ManufacturerID)
	}

	rows := [][2]string{
		{"BMC", report.Address},
		{"Session", fmt.Sprintf("cipher suite %d, %s privilege", report.CipherSuite, report.Privilege)},
		{"Manufacturer", manufacturer},
		{"Product ID", fmt.Sprintf("%d (0x%04X)", device.ProductID, device.ProductID)},
		{"Device ID", fmt.Sprintf("%d, revision %d", device.DeviceID, device.DeviceRevision)},
		{"Firmware", device.FirmwareVersion()},
		{"IPMI version", device.IPMIVersionString()},
		{"Device SDRs", strconv.FormatBool(device.ProvidesDeviceSDRs)},
	}

	if report.Power != nil {
		rows = append(rows, [2]string{"DCMI power", renderPower(*report.Power)})
	}

	if report.PCIeCooling != nil {
		state := "disabled"
		if *report.PCIeCooling {
			state = "enabled"
		}

		rows = append(rows, [2]string{"PCIe cooling", state})
	}

	for _, row := range rows {
		_, _ = fmt.Fprintf(table, "%s\t%s\n", row[0], row[1])
	}

	_ = table.Flush()

	if len(report.Sensors) > 0 {
		out.WriteString("\n")
		out.WriteString(renderSensors(report.Sensors))
	}

	return out.String()
}

// renderSensors formats the sensor table. Its columns are the number, name,
// entity, and reading. The number, name, and entity are the fields that
// identify a sensor in the configuration.
//
// Parameters:
//   - sensors: the sensors.
//
// Returns:
//   - string: the rendered table.
func renderSensors(sensors []Sensor) string {
	var out strings.Builder

	table := tabwriter.NewWriter(&out, 0, 0, tabPadding, ' ', 0)

	_, _ = fmt.Fprintln(table, "Number\tName\tEntity\tReading")

	for _, sensor := range sensors {
		reading := "unavailable"
		if sensor.Valid {
			reading = strings.TrimSpace(strconv.FormatFloat(sensor.Value, 'f', -1, 64) + " " + sensor.Unit.String())
		}

		_, _ = fmt.Fprintf(table, "0x%02X\t%s\t%d.%d\t%s\n",
			sensor.Number, sensor.Name, uint8(sensor.Entity), sensor.Instance, reading)
	}

	_ = table.Flush()

	return out.String()
}

// renderPower formats the DCMI power reading.
//
// Parameters:
//   - power: the reading.
//
// Returns:
//   - string: such as "112 W now, 115 W average over 1h0m0s".
func renderPower(power dcmi.PowerReading) string {
	if !power.Active {
		return "no measurement available"
	}

	return fmt.Sprintf("%d W now, %d W average over %s", power.Current, power.Average, power.Period)
}
