// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// Tick is one stored control tick in which gpsu set the fans.
type Tick struct {
	// Time is when it ran.
	Time time.Time

	// CPUMax is the hottest CPU in degrees Celsius.
	CPUMax float64

	// Inlet is the inlet temperature in degrees Celsius.
	Inlet float64

	// PowerWatts is the system power.
	PowerWatts float64

	// ControlTemp is the control temperature the curve was read at.
	ControlTemp float64

	// CommandPercent is the fan speed gpsu set.
	CommandPercent float64
}

// ControlTicks returns a server's ticks in which gpsu set the fans. They come
// oldest first. A tick counts when its sensors read and its command sent
// without error. Its mode must be manual. Observe mode must be off. It also
// needs every reading it carries.
//
// Parameters:
//   - ctx: cancellation.
//   - span: the server and the times.
//
// Returns:
//   - []Tick: the ticks.
//   - error: a failed query.
func (s *Store) ControlTicks(ctx context.Context, span Span) ([]Tick, error) {
	rows, err := s.db.QueryContext(ctx, s.dialect.rebind(`SELECT time_ms, cpu_max, inlet, power_watts,
		control_temp, command_percent FROM samples
		WHERE server = $1 AND time_ms >= $2 AND time_ms < $3 AND read_ok AND send_ok AND NOT observe
			AND mode = $4 AND cpu_max IS NOT NULL AND inlet IS NOT NULL AND power_watts IS NOT NULL
			AND control_temp IS NOT NULL AND command_percent IS NOT NULL
		ORDER BY time_ms`), span.Server, span.From.UnixMilli(), span.To.UnixMilli(), string(control.ModeManual))
	if err != nil {
		return nil, fmt.Errorf("store: query ticks: %w", err)
	}

	defer rows.Close()

	var ticks []Tick

	for rows.Next() {
		var (
			tick   Tick
			timeMS int64
		)

		err = rows.Scan(&timeMS, &tick.CPUMax, &tick.Inlet, &tick.PowerWatts, &tick.ControlTemp, &tick.CommandPercent)
		if err != nil {
			return nil, fmt.Errorf("store: read ticks: %w", err)
		}

		tick.Time = time.UnixMilli(timeMS)
		ticks = append(ticks, tick)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read ticks: %w", err)
	}

	return ticks, nil
}
