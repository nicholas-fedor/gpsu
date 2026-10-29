// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// Edits are what a command sets of a server's settings. A nil field stays as
// it is.
type Edits struct {
	// Limits are the hard limits to change.
	Limits LimitEdits

	// Anticipation is anticipation's settings to change.
	Anticipation AnticipationEdits

	// InletHold is the inlet hold's settings to change.
	InletHold InletHoldEdits

	// Host is the BMC's address, or nil.
	Host *string

	// Username is the BMC user name, or nil.
	Username *string

	// Template is the policy the server starts from, or nil.
	Template *string

	// Privilege is the session privilege level, or nil. "" is the default.
	Privilege *string

	// PCIeCooling is the iDRAC's cooling response to third-party PCIe cards,
	// or nil. "" leaves it alone.
	PCIeCooling *string

	// Passive sets passive mode, or is nil.
	Passive *bool

	// PasswordVault names the password's key in Vault, or is nil.
	PasswordVault *config.VaultSecret

	// Hysteresis overrides the template's hysteresis, or is nil.
	Hysteresis *Value[float64]

	// Interval is the time between control ticks, or nil.
	Interval *Value[time.Duration]

	// Timeout bounds one exchange with the BMC, or is nil.
	Timeout *Value[time.Duration]

	// CipherSuites are the cipher suites to propose, or nil.
	CipherSuites *Value[[]uint8]

	// Sensors are the sensor selectors to change.
	Sensors SensorEdits

	// NewPassword asks for a new password when a change keeps the server's
	// password otherwise.
	NewPassword bool
}

// Value is a new value for a setting that has a default. A nil Set returns
// the setting to its default.
type Value[T any] struct {
	// Set is the new value, or nil for the default.
	Set *T
}

// LimitEdits are the hard limits a command changes. A nil field stays as it
// is.
type LimitEdits struct {
	// ReassertEvery overrides how often the command is sent again.
	ReassertEvery *Value[time.Duration]

	// HandoffHold overrides how long a handoff lasts at least.
	HandoffHold *Value[time.Duration]

	// HandoffAfter overrides how long the fans run at their maximum first.
	HandoffAfter *Value[time.Duration]

	// MinPercent overrides the slowest fan speed.
	MinPercent *Value[float64]

	// MaxPercent overrides the fastest fan speed.
	MaxPercent *Value[float64]

	// MaxFallPerMinute overrides how fast the fan speed may fall.
	MaxFallPerMinute *Value[float64]

	// ReturnMargin overrides how far below a limit the curve takes over.
	ReturnMargin *Value[float64]
}

// SensorEdits are the sensor selectors a command changes. A nil field stays
// as it is.
type SensorEdits struct {
	// Inlet replaces the inlet selector, or is nil. A zero selector reads no
	// inlet.
	Inlet *control.Selector

	// Exhaust replaces the exhaust selector, or is nil. A zero selector reads
	// no exhaust.
	Exhaust *control.Selector

	// CPUs replace the CPU selectors, or are nil.
	CPUs []control.Selector

	// Defaults returns every selector to its default first.
	Defaults bool
}

// apply applies the edits to settings.
//
// Parameters:
//   - settings: the settings to change.
//   - name: the server's name. It stays as given.
func (e *Edits) apply(settings *config.Server, name string) {
	for _, field := range []struct {
		edit   *string
		target *string
	}{
		{edit: e.Host, target: &settings.Host},
		{edit: e.Username, target: &settings.Username},
		{edit: e.Template, target: &settings.Template},
		{edit: e.Privilege, target: &settings.Privilege},
		{edit: e.PCIeCooling, target: &settings.PCIeCooling},
	} {
		if field.edit != nil {
			*field.target = *field.edit
		}
	}

	if e.Passive != nil {
		settings.Passive = *e.Passive
	}

	if e.PasswordVault != nil {
		settings.PasswordVault = e.PasswordVault
	}

	applyValue(e.Hysteresis, &settings.Hysteresis)
	applyValue(e.Interval, &settings.Interval)
	applyValue(e.Timeout, &settings.Timeout)

	if e.CipherSuites != nil {
		settings.CipherSuites = nil
		if e.CipherSuites.Set != nil {
			settings.CipherSuites = *e.CipherSuites.Set
		}
	}

	e.Limits.apply(&settings.Limits)
	e.Sensors.apply(settings)
	e.Anticipation.apply(&settings.Anticipation)
	e.InletHold.apply(&settings.InletHold)

	settings.Name = name
}

// apply applies the limit edits to a server's limit overrides.
//
// Parameters:
//   - limits: the overrides to change.
func (l *LimitEdits) apply(limits *config.LimitOverrides) {
	applyValue(l.ReassertEvery, &limits.ReassertEvery)
	applyValue(l.HandoffHold, &limits.HandoffHold)
	applyValue(l.HandoffAfter, &limits.HandoffAfter)
	applyValue(l.MinPercent, &limits.MinPercent)
	applyValue(l.MaxPercent, &limits.MaxPercent)
	applyValue(l.MaxFallPerMinute, &limits.MaxFallPerMinute)
	applyValue(l.ReturnMargin, &limits.ReturnMargin)
}

// apply applies the sensor edits to a server's settings. Selectors left
// alone keep their current value. That is the default for a server with no
// sensors of its own.
//
// Parameters:
//   - settings: the settings to change.
func (s *SensorEdits) apply(settings *config.Server) {
	if s.Defaults {
		settings.Sensors = nil
	}

	if s.CPUs == nil && s.Inlet == nil && s.Exhaust == nil {
		return
	}

	sensors := control.DefaultSensors()
	if settings.Sensors != nil {
		sensors = *settings.Sensors
	}

	if s.CPUs != nil {
		sensors.CPUs = s.CPUs
	}

	if s.Inlet != nil {
		sensors.Inlet = *s.Inlet
	}

	if s.Exhaust != nil {
		sensors.Exhaust = *s.Exhaust
	}

	settings.Sensors = &sensors
}

// applyValue applies one edit of a setting with a default.
//
// Parameters:
//   - edit: the edit, or nil for none.
//   - target: the setting. Nil is its default.
func applyValue[T any](edit *Value[T], target **T) {
	if edit != nil {
		*target = edit.Set
	}
}
