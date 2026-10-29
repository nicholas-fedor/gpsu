// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/pflag"

	serverClient "github.com/nicholas-fedor/gpsu/internal/client/server"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// Server holds the flags of one command that adds or changes a server.
// Every setting with a default takes the value "default" to return to it.
type Server struct {
	// set is the flag set the flags were bound to. It tells which flags the
	// user passed.
	set *pflag.FlagSet

	// values are the string flags' values by flag name.
	values map[string]*string

	// CPUSensors are the --cpu-sensor values.
	CPUSensors []string

	// Passive is the --passive value.
	Passive bool

	// DefaultSensors is the --default-sensors value.
	DefaultSensors bool

	// NewPassword is the --password value.
	NewPassword bool
}

// Server flag names. The host, username, timeout, cipher-suites, and passive
// flags share their names with the probe and serve commands' flags.
const (
	// FlagTemplate is the policy the server starts from.
	FlagTemplate = "template"

	// FlagPrivilege is the session privilege level.
	FlagPrivilege = "privilege"

	// FlagPasswordVault names the password's key in Vault.
	FlagPasswordVault = "password-vault"

	// FlagHysteresis overrides the template's hysteresis.
	FlagHysteresis = "hysteresis"

	// FlagInterval is the time between control ticks.
	FlagInterval = "interval"

	// FlagMinPercent is the slowest fan speed.
	FlagMinPercent = "min-percent"

	// FlagMaxPercent is the fastest fan speed.
	FlagMaxPercent = "max-percent"

	// FlagMaxFallPerMinute is how fast the fan speed may fall.
	FlagMaxFallPerMinute = "max-fall-per-minute"

	// FlagReassertEvery is how often the command is sent again.
	FlagReassertEvery = "reassert-every"

	// FlagHandoffHold is how long a handoff lasts at least.
	FlagHandoffHold = "handoff-hold"

	// FlagHandoffAfter is how long the fans run at their maximum first.
	FlagHandoffAfter = "handoff-after"

	// FlagReturnMargin is how far below a limit the curve takes over.
	FlagReturnMargin = "return-margin"

	// FlagCPUSensor selects processor temperatures.
	FlagCPUSensor = "cpu-sensor"

	// FlagInletSensor selects the inlet temperature.
	FlagInletSensor = "inlet-sensor"

	// FlagExhaustSensor selects the exhaust temperature.
	FlagExhaustSensor = "exhaust-sensor"

	// FlagDefaultSensors returns every selector to its default.
	FlagDefaultSensors = "default-sensors"

	// FlagPassword asks for a new password.
	FlagPassword = "password"

	// FlagPCIeCooling is what the controller does with the iDRAC's cooling
	// response to third-party PCIe cards.
	FlagPCIeCooling = "pcie-cooling"

	// FlagAnticipation is how anticipation runs.
	FlagAnticipation = "anticipation"

	// FlagAnticipationRamp is the points anticipation adds for each 10 W.
	FlagAnticipationRamp = "anticipation-ramp"

	// FlagAnticipationLead is how long before expected load the ramp begins.
	FlagAnticipationLead = "anticipation-lead"

	// FlagInletHold is how the inlet hold runs.
	FlagInletHold = "inlet-hold"

	// FlagInletHoldTime is how long a new inlet reading must last.
	FlagInletHoldTime = "inlet-hold-time"
)

// Flag values with a meaning of their own.
const (
	// valueDefault returns a setting to its default.
	valueDefault = "default"

	// valueNone selects no sensor.
	valueNone = "none"

	// valueUnchanged leaves the iDRAC's PCIe cooling response alone.
	valueUnchanged = "unchanged"
)

// Bind registers the flags that set a server's settings on a flag set.
//
// Parameters:
//   - set: the command's flag set.
func (s *Server) Bind(set *pflag.FlagSet) {
	s.set, s.values = set, map[string]*string{}

	for _, flag := range []struct{ name, usage string }{
		{FlagHost, "the BMC's address with an optional port"},
		{FlagUsername, "the BMC user name"},
		{FlagTemplate, "the policy the server starts from: quiet, balanced, performance, or r730xd-legacy"},
		{FlagPrivilege, "user, operator, or administrator (default administrator)"},
		{FlagPasswordVault, "read the password from this key in Vault as [MOUNT:]PATH#KEY in place of a sealed one"},
		{FlagHysteresis, "degrees the temperature must fall before the fans slow (default: the template's)"},
		{FlagInterval, "time between control ticks such as 5s"},
		{FlagTimeout, "longest one exchange with the BMC may take such as 2s"},
		{FlagCipherSuites, "cipher suites to propose in order such as 17,3"},
		{FlagPCIeCooling, "the iDRAC's cooling response to third-party PCIe cards: enabled, disabled, or unchanged"},
		{FlagMinPercent, "slowest fan speed gpsu sets in percent"},
		{FlagMaxPercent, "fastest fan speed gpsu sets in percent"},
		{FlagMaxFallPerMinute, "most the fan speed falls in a minute in percent"},
		{FlagReassertEvery, "how often gpsu sends the current command again"},
		{FlagHandoffHold, "least time control stays with the iDRAC or the fans stay at their maximum"},
		{FlagHandoffAfter, "how long the fans run at their maximum before a rising temperature goes to the iDRAC"},
		{FlagReturnMargin, "degrees below its limit the control temperature must fall for the curve to take over"},
		{FlagInletSensor, "the inlet sensor as a selector such as \"name=Inlet Temp\", or none"},
		{FlagExhaustSensor, "the exhaust sensor as a selector such as number=1, or none"},
		{FlagAnticipation, "ramp the fans before load that recurs daily: off, record, alternate, or on (default off)"},
		{FlagAnticipationRamp, "points of fan speed anticipation adds for each 10 W of expected load (default 4)"},
		{FlagAnticipationLead, "how long before expected load anticipation starts such as 1m (default 1m)"},
		{FlagInletHold, "wait for a new inlet reading to last before offsets use it: off, record, or on (default off)"},
		{FlagInletHoldTime, "how long a new inlet reading must last such as 30m (default 30m)"},
	} {
		value := ""

		s.values[flag.name] = &value
		set.StringVar(&value, flag.name, "", flag.usage)
	}

	set.StringArrayVar(&s.CPUSensors, FlagCPUSensor, nil,
		"a CPU sensor selector such as entity=3. Repeat it for several. They replace the CPU selectors")
	set.BoolVar(&s.Passive, FlagPassive, false, "decide and record fan speeds without sending any fan command")
	set.BoolVar(&s.DefaultSensors, FlagDefaultSensors, false, "return every sensor selector to its default first")
}

// BindPassword registers the flag that asks for a new password on a flag set.
//
// Parameters:
//   - set: the command's flag set.
func (s *Server) BindPassword(set *pflag.FlagSet) {
	set.BoolVar(&s.NewPassword, FlagPassword, false, "ask for a new BMC password and seal it")
}

// Resolve reads the flags the user passed as edits.
//
// Returns:
//   - serverClient.Edits: the edits.
//   - error: [config.ErrInvalidSetting] for a value that does not parse.
func (s *Server) Resolve() (serverClient.Edits, error) {
	edits, err := s.edits()
	if err != nil {
		return serverClient.Edits{}, fmt.Errorf("%w: %w", config.ErrInvalidSetting, err)
	}

	return edits, nil
}

// changed reports whether the user passed a flag.
//
// Parameters:
//   - name: the flag's name.
//
// Returns:
//   - bool: true for a flag passed.
func (s *Server) changed(name string) bool {
	return s.set != nil && s.set.Changed(name)
}

// durations reads the flags that take a duration.
//
// Parameters:
//   - edits: the edits to fill.
//
// Returns:
//   - error: a value that is not a positive duration.
func (s *Server) durations(edits *serverClient.Edits) error {
	var errs []error

	for name, target := range map[string]**serverClient.Value[time.Duration]{
		FlagInterval: &edits.Interval, FlagTimeout: &edits.Timeout, FlagReassertEvery: &edits.Limits.ReassertEvery,
		FlagHandoffHold: &edits.Limits.HandoffHold, FlagHandoffAfter: &edits.Limits.HandoffAfter,
		FlagAnticipationLead: &edits.Anticipation.Lead, FlagInletHoldTime: &edits.InletHold.Hold,
	} {
		if !s.changed(name) {
			continue
		}

		*target, errs = parseValue(name, *s.values[name], time.ParseDuration, errs)
	}

	return errors.Join(errs...)
}

// edits reads the flags the user passed.
//
// Returns:
//   - serverClient.Edits: the edits.
//   - error: the first value that does not parse.
func (s *Server) edits() (serverClient.Edits, error) {
	var edits serverClient.Edits

	edits.NewPassword = s.NewPassword

	for name, target := range map[string]**string{
		FlagHost: &edits.Host, FlagUsername: &edits.Username, FlagTemplate: &edits.Template,
		FlagPrivilege: &edits.Privilege,
	} {
		if s.changed(name) {
			*target = s.values[name]
		}
	}

	if s.changed(FlagPassive) {
		edits.Passive = &s.Passive
	}

	for name, target := range map[string]**string{
		FlagAnticipation: &edits.Anticipation.Trial, FlagInletHold: &edits.InletHold.Trial,
	} {
		if !s.changed(name) {
			continue
		}

		trial := *s.values[name]
		if trial == valueDefault {
			trial = string(control.TrialOff)
		}

		*target = &trial
	}

	if s.changed(FlagPCIeCooling) {
		cooling := *s.values[FlagPCIeCooling]
		if cooling == valueUnchanged || cooling == valueDefault {
			cooling = string(control.PCIeUnchanged)
		}

		edits.PCIeCooling = &cooling
	}

	err := errors.Join(s.vault(&edits), s.durations(&edits), s.numbers(&edits), s.suites(&edits), s.sensors(&edits))

	return edits, err
}

// numbers reads the flags that take a number.
//
// Parameters:
//   - edits: the edits to fill.
//
// Returns:
//   - error: a value that is not a number.
func (s *Server) numbers(edits *serverClient.Edits) error {
	var errs []error

	parse := func(text string) (float64, error) { return strconv.ParseFloat(text, 64) }

	for name, target := range map[string]**serverClient.Value[float64]{
		FlagHysteresis: &edits.Hysteresis, FlagMinPercent: &edits.Limits.MinPercent,
		FlagMaxPercent: &edits.Limits.MaxPercent, FlagMaxFallPerMinute: &edits.Limits.MaxFallPerMinute,
		FlagReturnMargin: &edits.Limits.ReturnMargin, FlagAnticipationRamp: &edits.Anticipation.Ramp,
	} {
		if !s.changed(name) {
			continue
		}

		*target, errs = parseValue(name, *s.values[name], parse, errs)
	}

	return errors.Join(errs...)
}

// sensors reads the sensor selector flags.
//
// Parameters:
//   - edits: the edits to fill.
//
// Returns:
//   - error: a selector that does not parse.
func (s *Server) sensors(edits *serverClient.Edits) error {
	edits.Sensors.Defaults = s.DefaultSensors

	var errs []error

	for _, text := range s.CPUSensors {
		selector, err := control.ParseSelector(text)
		if err != nil {
			errs = append(errs, fmt.Errorf("--%s: %w", FlagCPUSensor, err))
		}

		edits.Sensors.CPUs = append(edits.Sensors.CPUs, selector)
	}

	for name, target := range map[string]**control.Selector{
		FlagInletSensor: &edits.Sensors.Inlet, FlagExhaustSensor: &edits.Sensors.Exhaust,
	} {
		if !s.changed(name) {
			continue
		}

		text := strings.TrimSpace(*s.values[name])
		if text == valueNone {
			*target = &control.Selector{Number: nil, Entity: nil, Instance: nil, Name: ""}

			continue
		}

		selector, err := control.ParseSelector(text)
		if err != nil {
			errs = append(errs, fmt.Errorf("--%s: %w", name, err))
		}

		*target = &selector
	}

	return errors.Join(errs...)
}

// suites reads the --cipher-suites flag.
//
// Parameters:
//   - edits: the edits to fill.
//
// Returns:
//   - error: a list of suites that does not parse.
func (s *Server) suites(edits *serverClient.Edits) error {
	if !s.changed(FlagCipherSuites) {
		return nil
	}

	var errs []error

	edits.CipherSuites, errs = parseValue(FlagCipherSuites, *s.values[FlagCipherSuites], config.ParseCipherSuites, nil)

	return errors.Join(errs...)
}

// vault reads the --password-vault flag.
//
// Parameters:
//   - edits: the edits to fill.
//
// Returns:
//   - error: a value without a path or a key.
func (s *Server) vault(edits *serverClient.Edits) error {
	if !s.changed(FlagPasswordVault) {
		return nil
	}

	secret, err := config.ParseVaultSecret(*s.values[FlagPasswordVault])
	if err != nil {
		return fmt.Errorf("--%s: %w", FlagPasswordVault, err)
	}

	edits.PasswordVault = secret

	return nil
}

// parseValue reads a flag that returns to its default with "default".
//
// Parameters:
//   - name: the flag's name.
//   - text: its value.
//   - parse: parses any other value.
//   - errs: the errors so far.
//
// Returns:
//   - *serverClient.Value[T]: the new value.
//   - []error: errs with this flag's error added.
func parseValue[T any](
	name, text string, parse func(string) (T, error), errs []error,
) (*serverClient.Value[T], []error) {
	text = strings.TrimSpace(text)
	if text == valueDefault {
		return &serverClient.Value[T]{Set: nil}, errs
	}

	value, err := parse(text)
	if err != nil {
		return nil, append(errs, fmt.Errorf("--%s: %q is not valid: %w", name, text, err))
	}

	return &serverClient.Value[T]{Set: &value}, errs
}
