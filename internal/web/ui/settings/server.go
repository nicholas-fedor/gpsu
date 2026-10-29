// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

// ServerForm is the page that adds a server or changes one. Its values are
// what the form shows. An empty value with a default shows the default as
// its placeholder.
type ServerForm struct {
	// Notice confirms a change, or is "".
	Notice string

	// Error explains a change that failed, or is "".
	Error string

	// CSRFToken is the session's token. Every form sends it.
	CSRFToken string

	// Name names the server, or is what an admin typed for a new one.
	Name string

	// Banner says what saving does.
	Banner string

	// BannerDetail says more about it.
	BannerDetail string

	// Host is the BMC's address.
	Host string

	// Username is the BMC user name.
	Username string

	// PasswordVault names the password's key in Vault as [mount:]path#key,
	// or is "" for a sealed password.
	PasswordVault string

	// Privilege is the session privilege level.
	Privilege string

	// PCIeCooling is the chosen PCIe cooling response, or "" to leave it
	// alone.
	PCIeCooling string

	// PCIeNow is the PCIe cooling response the iDRAC has, "Enabled" or
	// "Disabled", or "" when it is not known.
	PCIeNow string

	// CipherSuites are the cipher suites to propose, or "".
	CipherSuites string

	// Timeout bounds one exchange, or is "".
	Timeout string

	// Template names the policy the server starts from.
	Template string

	// Hysteresis overrides the template's, or is "".
	Hysteresis string

	// Anticipation is how anticipation runs such as "record", or "" for off.
	Anticipation string

	// AnticipationRamp overrides the default ramp, or is "".
	AnticipationRamp string

	// AnticipationLead overrides the default lead, or is "".
	AnticipationLead string

	// InletHold is how the inlet hold runs such as "record", or "" for off.
	InletHold string

	// InletHoldTime overrides the default hold time, or is "".
	InletHoldTime string

	// Interval is the time between ticks, or "".
	Interval string

	// SensorText says which sensors gpsu reads now.
	SensorText string

	// Defaults are each setting's default for its placeholder.
	Defaults ServerDefaults

	// Tabs are the Settings pages' tabs.
	Tabs []Tab

	// Templates are the templates to pick from.
	Templates []Option

	// Privileges are the privilege levels to pick from.
	Privileges []Option

	// PCIeChoices are what to do with the iDRAC's cooling response to
	// third-party PCIe cards.
	PCIeChoices []Option

	// Limits are the hard limits in order.
	Limits []LimitField

	// Sensors are the sensors a read found with the role each has, or nil
	// before a read.
	Sensors []SensorChoice

	// New reports a server not added yet.
	New bool

	// Sealed reports a password sealed in the database.
	Sealed bool

	// Passive sets passive mode.
	Passive bool

	// Running reports a server whose controller runs. Only such a server
	// can read its sensors.
	Running bool

	// ResetSensors returns the sensors to the defaults when the form is
	// saved.
	ResetSensors bool
}

// ServerDefaults are the defaults the form shows as placeholders.
type ServerDefaults struct {
	// CipherSuites are the default cipher suites.
	CipherSuites string

	// Timeout is the default timeout.
	Timeout string

	// Interval is the default interval.
	Interval string

	// AnticipationRamp is the default ramp such as "4".
	AnticipationRamp string

	// AnticipationLead is the default lead such as "1m".
	AnticipationLead string

	// InletHoldTime is the default hold time such as "30m".
	InletHoldTime string
}

// LimitField is one hard limit on the form.
type LimitField struct {
	// Key names its form field.
	Key string

	// Label names it.
	Label string

	// Value is its value, or "" for its default.
	Value string

	// Default is its default with its unit.
	Default string

	// Unit is its unit such as "%".
	Unit string
}

// SensorChoice is one temperature sensor a read found and the role an admin
// gives it.
type SensorChoice struct {
	// Number is the sensor number such as "0x04".
	Number string

	// Name is the sensor ID string.
	Name string

	// Reading is its value with its unit, or "unavailable".
	Reading string

	// Role is "cpu", "inlet", "exhaust", or "" for a sensor gpsu does not
	// read.
	Role string
}

// Lists the server form chooses from.
var (
	// Roles are the roles a temperature sensor can have.
	Roles = []Option{
		{Value: "", Label: "Not read"},
		{Value: "cpu", Label: "CPU"},
		{Value: "inlet", Label: "Inlet"},
		{Value: "exhaust", Label: "Exhaust"},
	}

	// modes are the fan control modes. The form sends the value as mode.
	modes = []Option{{Value: "active", Label: "Active"}, {Value: "passive", Label: "Passive"}}

	// holdTrials are the ways the inlet hold can run. It can't alternate.
	holdTrials = []ui.Trial{ui.Trials[0], ui.Trials[1], ui.Trials[3]}
)
