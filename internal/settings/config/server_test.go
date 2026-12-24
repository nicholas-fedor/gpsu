// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// TestLimitOverridesApply covers that only the fields set change.
func TestLimitOverridesApply(t *testing.T) {
	t.Parallel()

	step, reassert, after := 10.0, 30*time.Second, 2*time.Minute
	limits := LimitOverrides{
		ReassertEvery: &reassert, HandoffHold: nil, HandoffAfter: &after, MinPercent: nil, MaxPercent: nil,
		MaxFallPerMinute: &step, ReturnMargin: nil,
	}.Apply(DefaultLimits())

	want := DefaultLimits()
	want.ReassertEvery, want.HandoffAfter, want.MaxFallPerMinute = reassert, after, step

	assert.Equal(t, want, limits)
}

// fixedPassword is a fixed BMC password for the server tests.
type fixedPassword string

// Resolve returns the password.
//
// Returns:
//   - secret.Secret: the password.
//   - error: nil.
func (p fixedPassword) Resolve(context.Context) (secret.Secret, error) {
	return secret.Secret(p), nil
}

// minimalServer returns a server that sets only what has no default.
//
// Returns:
//   - Server: the server.
func minimalServer() Server {
	return Server{
		Limits: LimitOverrides{}, Timeout: nil, Sensors: nil, Interval: nil, Hysteresis: nil, PasswordVault: nil,
		Name: "r730xd", Host: "idrac.example", Username: "gpsu", Template: control.TemplateLegacy, Privilege: "",
		CipherSuites: nil, Passive: false, Anticipation: AnticipationSettings{}, InletHold: InletHoldSettings{},
	}
}

// TestServerResolveMinimal covers a server that sets only what has no
// default. The rest take their defaults. These include the suites, limits,
// and privilege.
func TestServerResolveMinimal(t *testing.T) {
	t.Parallel()

	server := minimalServer()

	target, err := server.Resolve(fixedPassword("hunter2"), false)
	require.NoError(t, err)

	legacy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	assert.Equal(t, secret.Secret("hunter2"), resolved(t, target.Session.Password))

	target.Session.Password = nil

	assert.Equal(t, Target{
		Session: lanplus.Config{
			Address: "idrac.example", Username: "gpsu", Password: nil, BMCKey: "",
			CipherSuites: []uint8{17, 3}, Timeout: DefaultTimeout, Retries: 0, Privilege: ipmi.PrivilegeAdministrator,
		},
		Control: control.Config{
			Name: "r730xd", Sensors: control.DefaultSensors(), Policy: legacy, Limits: DefaultLimits(),
			Interval: DefaultInterval, Passive: false,
			Anticipation: control.Anticipation{Trial: "", Ramp: DefaultAnticipationRamp, Lead: DefaultAnticipationLead},
			InletHold:    control.InletHold{Trial: "", Hold: DefaultInletHold},
		},
	}, target)
}

// TestServerResolveFull covers every field a server can set. These include
// custom sensors, partial limit overrides, and a hysteresis over the
// template's.
func TestServerResolveFull(t *testing.T) {
	t.Parallel()

	number := uint8(14)
	server := Server{
		Name: "lab", Host: "192.0.2.10:6230", Username: "admin", CipherSuites: []uint8{3}, Privilege: "User",
		Timeout: new(5 * time.Second), Interval: new(30 * time.Second), Hysteresis: new(2.0), Passive: true,
		Template: "balanced", PasswordVault: &VaultSecret{Mount: "", Path: "gpsu/lab", Key: "password"},
		Sensors: &control.Sensors{
			CPUs: []control.Selector{{Number: &number}}, Inlet: control.Selector{Name: "Ambient"},
			Exhaust: control.Selector{},
		},
		Limits:       LimitOverrides{MinPercent: new(20.0), HandoffHold: new(5 * time.Minute), HandoffAfter: new(time.Duration(0))},
		Anticipation: AnticipationSettings{Trial: "alternate", Ramp: new(6.0), Lead: new(2 * time.Minute)},
		InletHold:    InletHoldSettings{Trial: "record", Hold: new(10 * time.Minute)},
		PCIeCooling:  "disabled",
	}

	target, err := server.Resolve(fixedPassword("p"), false)
	require.NoError(t, err)

	limits := DefaultLimits()
	limits.MinPercent, limits.HandoffHold, limits.HandoffAfter = 20, 5*time.Minute, 0

	assert.Equal(t, []uint8{3}, target.Session.CipherSuites)
	assert.Equal(t, ipmi.PrivilegeUser, target.Session.Privilege, "a user-level session suits passive mode")
	assert.Equal(t, 5*time.Second, target.Session.Timeout)
	assert.Equal(t, 30*time.Second, target.Control.Interval)
	assert.True(t, target.Control.Passive)
	assert.Equal(t, limits, target.Control.Limits)
	assert.InDelta(t, 2, target.Control.Policy.Hysteresis, 0)
	assert.Equal(t, control.Anticipation{Trial: control.TrialAlternate, Ramp: 6, Lead: 2 * time.Minute},
		target.Control.Anticipation)
	assert.Equal(t, control.InletHold{Trial: control.TrialRecord, Hold: 10 * time.Minute}, target.Control.InletHold)
	assert.Equal(t, control.PCIeDisabled, target.Control.PCIeCooling)
	assert.Equal(t, control.Sensors{
		CPUs:    []control.Selector{{Number: &number, Entity: nil, Instance: nil, Name: ""}},
		Inlet:   control.Selector{Number: nil, Entity: nil, Instance: nil, Name: "Ambient"},
		Exhaust: control.Selector{Number: nil, Entity: nil, Instance: nil, Name: ""},
	}, target.Control.Sensors)
}

// TestServerResolvePassive covers passive mode forced for every server. A
// session below administrator then needs nothing more.
func TestServerResolvePassive(t *testing.T) {
	t.Parallel()

	server := minimalServer()
	server.Privilege = "operator"

	_, err := server.Resolve(fixedPassword("p"), false)
	require.ErrorIs(t, err, ErrInvalidSetting, "an operator session cannot send fan commands")
	assert.Equal(t, "A privilege below administrator needs passive mode.", refusal.Sentence(err))

	target, err := server.Resolve(fixedPassword("p"), true)
	require.NoError(t, err)
	assert.True(t, target.Control.Passive)
}

// TestServerResolveRejects covers each invalid server. Every one is an
// invalid setting and says why in plain sentences. What the control package
// refuses keeps its words.
func TestServerResolveRejects(t *testing.T) {
	t.Parallel()

	const (
		badName = "can't be a server's name. Use up to 63 lowercase letters, digits, dots, dashes, and underscores. " +
			"Start with a letter or a digit."
		vaultKey = "The password in Vault must look like kv:gpsu/r730xd#password."
	)

	tests := map[string]struct {
		change func(s *Server)
		want   string
	}{
		"no name":        {func(s *Server) { s.Name = "" }, `"" ` + badName},
		"uppercase name": {func(s *Server) { s.Name = "R730xd" }, `"R730xd" ` + badName},
		"slash in name":  {func(s *Server) { s.Name = "a/b" }, `"a/b" ` + badName},
		"no host":        {func(s *Server) { s.Host = "" }, "Enter a host."},
		"no user":        {func(s *Server) { s.Username = "" }, "Enter a username."},
		"no template":    {func(s *Server) { s.Template = "" }, "Choose a template."},
		"unknown template": {
			func(s *Server) { s.Template = "loud" },
			`No template is named "loud". Choose one of balanced, performance, quiet, r730xd-legacy.`,
		},
		"unsupported suite": {
			func(s *Server) { s.CipherSuites = []uint8{1} }, "The cipher suite must be 3 or 17, not 1.",
		},
		"zero timeout": {func(s *Server) { s.Timeout = new(time.Duration(0)) }, "The timeout must be longer than zero."},
		"minimum above maximum": {
			func(s *Server) { s.Limits.MinPercent, s.Limits.MaxPercent = new(90.0), new(50.0) },
			"The minimum fan speed can't be above the maximum fan speed.",
		},
		"inlet required": {
			func(s *Server) {
				s.Template, s.Sensors = control.TemplateBalanced, &control.Sensors{CPUs: []control.Selector{{Entity: new(uint8(3))}}}
			},
			"This template needs an inlet sensor. Pick one.",
		},
		"unknown privilege": {
			func(s *Server) { s.Privilege = "root" }, `The privilege must be user, operator, or administrator, not "root".`,
		},
		"unsafe vault path": {func(s *Server) { s.PasswordVault = &VaultSecret{Path: "../p", Key: "k"} }, vaultKey},
		"vault key missing": {func(s *Server) { s.PasswordVault = &VaultSecret{Path: "p"} }, vaultKey},
		"two problems": {
			func(s *Server) { s.Hysteresis, s.Limits.MaxFallPerMinute = new(-1.0), new(0.0) },
			"The hysteresis can't be negative. The maximum slowdown per minute must be above 0%.",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			server := minimalServer()
			test.change(&server)

			_, err := server.Resolve(fixedPassword("p"), false)
			require.ErrorIs(t, err, ErrInvalidSetting)
			assert.Equal(t, test.want, refusal.Sentence(err))
		})
	}
}
