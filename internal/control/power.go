// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"context"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
)

// powerMeter reads the DCMI power reading. After a first failure it asks again
// at the next tick. Each further failure in a row makes it wait longer. An
// answer ends the waiting.
type powerMeter struct {
	// askAt is the earliest time of the next request.
	askAt time.Time

	// wait is the wait if the next request fails. It is zero after an answer.
	wait time.Duration
}

// Waits between failed power readings. A BMC without DCMI never answers with a
// reading. One that ignores the request also holds up the tick for several
// seconds and costs the session.
const (
	// firstPowerWait is the wait after the second failure in a row. The first
	// failure has none. Learning drops a window that lacks power for more than
	// three intervals, and a request without an answer already takes one.
	firstPowerWait = time.Second

	// maxPowerWait is the longest wait.
	maxPowerWait = time.Hour

	// powerWaitGrowth multiplies the wait after each further failure.
	powerWaitGrowth = 2
)

// read reads the power unless the meter still waits after a failure. A wait
// starts when the request fails, which can be several seconds after it was sent.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session.
//
// Returns:
//   - *dcmi.PowerReading: the reading, or nil when waiting, inactive, or
//     failed.
func (m *powerMeter) read(ctx context.Context, sender ipmi.Sender) *dcmi.PowerReading {
	if time.Now().Before(m.askAt) {
		return nil
	}

	power, err := dcmi.GetPowerReading(ctx, sender)
	if err != nil {
		m.askAt = time.Now().Add(m.wait)
		m.wait = min(max(powerWaitGrowth*m.wait, firstPowerWait), maxPowerWait)

		return nil
	}

	m.wait = 0

	if !power.Active {
		return nil
	}

	return &power
}
