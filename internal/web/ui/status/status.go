// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import "github.com/nicholas-fedor/gpsu/internal/web/ui"

// View is the Status page.
type View struct {
	// Summary says gpsu's version and how long it has run.
	Summary string

	// Startup are the startup settings gpsu started with.
	Startup []Fact

	// Connections are each server's BMC connection.
	Connections []Connection

	// Services are the services gpsu depends on.
	Services []Service

	// Retention says how long gpsu keeps each kind of data.
	Retention []Fact
}

// Connection is one server's BMC connection.
type Connection struct {
	// Server is the server's name.
	Server string

	// Address is its BMC's address.
	Address string

	// Session says how the BMC answers. An example is "Open".
	Session string

	// ReadTime is the slow end of how long reads take. An example is "38 ms p95".
	ReadTime string

	// Errors counts the failed ticks in the last hour.
	Errors string

	// Control says who controls the fans.
	Control string

	// Tone is how the session reads at a glance.
	Tone ui.Tone
}

// Service is one service gpsu depends on.
type Service struct {
	// Name names it.
	Name string

	// Detail says more about it.
	Detail string

	// State says how it is. An example is "Healthy".
	State string

	// Tone is how the state reads at a glance.
	Tone ui.Tone
}

// Fact is one labeled value.
type Fact struct {
	// Label names it.
	Label string

	// Value is its value.
	Value string
}
