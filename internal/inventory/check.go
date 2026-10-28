// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory

import (
	"context"
	"errors"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
	"github.com/nicholas-fedor/gpsu/internal/probe"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// Check is what a test of a server read from its BMC.
type Check struct {
	// Roles are the role the server's selectors give each of the report's
	// sensors in the same order. A sensor gpsu does not read has "".
	Roles []control.Role
	// Report is what the BMC reported. Its address is the server's host.
	Report probe.Report
}

// Test reads a running server's BMC over its controller's session. It opens
// no second session. It also logs in no more often than the controller may.
// A server that waits after a refused login reports that wait.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - actor: the admin.
//   - name: the server's name.
//
// Returns:
//   - Check: what the BMC reported and which sensors gpsu reads.
//   - error: [ErrForbidden], [ErrUnknown], [ErrNotRunning] with why the
//     server did not start, or [ErrTest] wrapping the BMC's failure.
func (s *Service) Test(ctx context.Context, actor Actor, name string) (Check, error) {
	if !actor.Role.Allows(auth.RoleAdmin) {
		return Check{}, ErrForbidden
	}

	server, err := s.Get(ctx, name)
	if err != nil {
		return Check{}, err
	}

	session, ok := s.cfg.Fleet.Session(name)
	if !ok {
		if server.Problem != "" {
			return Check{}, refusal.Newf(ErrNotRunning, "fan control isn't running. %s", server.Problem)
		}

		return Check{}, refusal.Newf(ErrNotRunning, "fan control isn't running for %s yet", name)
	}

	report, err := probe.Describe(ctx, session)
	if err != nil {
		s.cfg.Log.Warn(ctx, "A test failed", keyServer, name, keyError, err)

		if errors.Is(err, lanplus.ErrLoginBackoff) {
			return Check{}, refusal.Wrap(ErrTest,
				"the iDRAC refused gpsu's last login. gpsu waits before it logs in again", err)
		}

		return Check{}, refusal.Wrap(ErrTest, "the test couldn't read the BMC. The log has the cause", err)
	}

	report.Address = server.Settings.Host

	sensors := control.DefaultSensors()
	if server.Settings.Sensors != nil {
		sensors = *server.Settings.Sensors
	}

	return Check{Report: report, Roles: sensors.Roles(recordsOf(report.Sensors))}, nil
}

// recordsOf returns the fields of each probed sensor that selectors match.
//
// Parameters:
//   - sensors: the probed sensors.
//
// Returns:
//   - []sdr.FullSensor: the records in the same order.
func recordsOf(sensors []probe.Sensor) []sdr.FullSensor {
	records := make([]sdr.FullSensor, 0, len(sensors))

	for _, sensor := range sensors {
		var record sdr.FullSensor

		record.Name, record.Number, record.Entity = sensor.Name, sensor.Number, sensor.Entity
		record.EntityInstance, record.Type, record.Unit = sensor.Instance, sensor.Type, sensor.Unit
		records = append(records, record)
	}

	return records
}
