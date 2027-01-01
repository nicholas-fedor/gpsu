// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"context"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
)

// powerMeter reads the DCMI power reading. Each failure in a row doubles the
// wait before the next request. An answer ends the waiting.
type powerMeter struct {
	// askAt is the earliest time of the next request.
	askAt time.Time

	// wait is the wait after the last failure. It is zero after an answer.
	wait time.Duration
}

// Waits between failed power readings. A BMC without DCMI never answers with a
// reading. One that ignores the request also holds up the tick for several
// seconds and costs the session.
const (
	// firstPowerWait is the wait after the first failure. With an interval of a
	// second or more, the next tick asks again. Learning drops a window that
	// lacks power for more than three ticks.
	firstPowerWait = time.Second

	// maxPowerWait is the longest wait.
	maxPowerWait = time.Hour

	// powerWaitGrowth multiplies the wait after each further failure.
	powerWaitGrowth = 2
)

// read reads the power unless the meter still waits after a failure.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session.
//   - now: the tick's time.
//
// Returns:
//   - *dcmi.PowerReading: the reading, or nil when waiting, inactive, or
//     failed.
func (m *powerMeter) read(ctx context.Context, sender ipmi.Sender, now time.Time) *dcmi.PowerReading {
	if now.Before(m.askAt) {
		return nil
	}

	power, err := dcmi.GetPowerReading(ctx, sender)
	if err != nil {
		m.wait = min(max(powerWaitGrowth*m.wait, firstPowerWait), maxPowerWait)
		m.askAt = now.Add(m.wait)

		return nil
	}

	m.wait = 0

	if !power.Active {
		return nil
	}

	return &power
}
