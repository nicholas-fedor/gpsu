// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package probe

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/nicholas-fedor/gpsu/internal/cmd/options"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
)

// Prober logs in to a BMC and describes it.
type Prober interface {
	// Probe opens a session, reads the BMC's Device ID, and closes the
	// session.
	//
	// Parameters:
	//   - ctx: cancellation and deadline.
	//   - bmc: the BMC to probe.
	//
	// Returns:
	//   - Report: what the BMC reported.
	//   - error: a login or exchange failure.
	Probe(ctx context.Context, bmc options.BMC) (Report, error)
}

// Report is what a probe found.
type Report struct {
	// Power is the DCMI power reading, or nil when the BMC has no DCMI.
	Power *dcmi.PowerReading

	// Address is the BMC that was probed.
	Address string

	// Sensors are the BMC's analog sensors and their readings.
	Sensors []SensorReport

	// Device is the BMC's Get Device ID response.
	Device ipmi.DeviceID

	// CipherSuite is the negotiated cipher suite ID.
	CipherSuite uint8

	// Privilege is the session's privilege level.
	Privilege ipmi.Privilege
}

// SensorReport is one sensor and its reading.
type SensorReport struct {
	// Name is the sensor ID string.
	Name string

	// Value is the reading in Unit, valid when Valid is true.
	Value float64

	// Number is the sensor number.
	Number uint8

	// Entity is the monitored entity.
	Entity sdr.EntityID

	// Instance is the entity instance.
	Instance uint8

	// Unit is the reading's unit.
	Unit sdr.Unit

	// Valid reports a reading that is available and converts.
	Valid bool
}

// tabPadding is the space between a report label and its value.
const tabPadding = 2

// manufacturers names the IANA enterprise numbers gpsu knows.
var manufacturers = map[uint32]string{
	ipmi.ManufacturerDell: "Dell Inc.",
}

// NewCommand returns the probe command.
//
// Parameters:
//   - ctx: cancellation and deadline for the probe.
//   - stdout: stream the report is written to.
//   - prober: logs in and reads the Device ID.
//   - lookupEnv: reads the BMC environment variables.
//   - readFile: reads the password file.
//
// Returns:
//   - *cobra.Command: the probe command.
func NewCommand(
	ctx context.Context, stdout io.Writer, prober Prober, lookupEnv options.LookupEnv, readFile options.ReadFile,
) *cobra.Command {
	var flags options.BMCFlags

	command := &cobra.Command{
		Use:   "probe",
		Short: "Log in to a BMC and report what it is and what its sensors read",
		Long: `Log in to a BMC over IPMI-over-LAN, read its Device ID, every analog sensor,
and its DCMI power reading, and log out.

The probe changes nothing on the BMC. Use it to check the address,
credentials, and cipher suites before running the controller, and to find the
sensor numbers, names, and entities to select in the configuration. The user
needs the Administrator privilege level for IPMI over LAN, as Dell's fan
commands require it.`,
		Example: `# Probe an iDRAC with the password in a file.
gpsu probe --host idrac.example --username gpsu --password-file /run/secrets/idrac

# The same, with settings from the environment.
GPSU_BMC_HOST=idrac.example GPSU_BMC_USERNAME=gpsu GPSU_BMC_PASSWORD_FILE=/run/secrets/idrac gpsu probe`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			bmc, err := options.ResolveBMC(command.Flags(), lookupEnv, readFile)
			if err != nil {
				return fmt.Errorf("probe: %w", err)
			}

			report, err := prober.Probe(ctx, bmc)
			if err != nil {
				return fmt.Errorf("probe %s: %w", bmc.Address, err)
			}

			return options.WriteString(stdout, Format(report))
		},
	}
	options.BindBMC(command, &flags)

	return command
}

// Format renders a report as aligned label and value lines.
//
// Parameters:
//   - report: the probe report.
//
// Returns:
//   - string: the rendered report.
func Format(report Report) string {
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
		rows = append(rows, [2]string{"DCMI power", formatPower(*report.Power)})
	}

	for _, row := range rows {
		_, _ = fmt.Fprintf(table, "%s\t%s\n", row[0], row[1])
	}

	_ = table.Flush()

	if len(report.Sensors) > 0 {
		out.WriteString("\n")
		out.WriteString(formatSensors(report.Sensors))
	}

	return out.String()
}

// formatSensors renders the sensor table: number, name, entity, and reading,
// the way ipmitool's "sdr elist" identifies them.
//
// Parameters:
//   - sensors: the sensors.
//
// Returns:
//   - string: the rendered table.
func formatSensors(sensors []SensorReport) string {
	var out strings.Builder

	table := tabwriter.NewWriter(&out, 0, 0, tabPadding, ' ', 0)

	_, _ = fmt.Fprintln(table, "Number\tName\tEntity\tReading")

	for _, sensor := range sensors {
		reading := "unavailable"
		if sensor.Valid {
			reading = strconv.FormatFloat(sensor.Value, 'f', -1, 64) + " " + sensor.Unit.String()
		}

		_, _ = fmt.Fprintf(table, "0x%02X\t%s\t%d.%d\t%s\n",
			sensor.Number, sensor.Name, uint8(sensor.Entity), sensor.Instance, strings.TrimSpace(reading))
	}

	_ = table.Flush()

	return out.String()
}

// formatPower renders the DCMI power reading.
//
// Parameters:
//   - power: the reading.
//
// Returns:
//   - string: such as "112 W now, 115 W average over 1h0m0s".
func formatPower(power dcmi.PowerReading) string {
	if !power.Active {
		return "no measurement available"
	}

	return fmt.Sprintf("%d W now, %d W average over %s", power.Current, power.Average, power.Period)
}
