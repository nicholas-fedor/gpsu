// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/forecast"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// powerHistory reads the power readings forecasts are found from.
type powerHistory struct {
	// store keeps the samples.
	store *store.Store
}

// mostReadings bounds one server's query. It covers a week of readings one
// second apart.
const mostReadings = 7 * 24 * 3600

var _ forecast.History = powerHistory{store: nil}

// Power returns a server's power readings between two times. Samples
// without a power reading are left out.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
//   - from: the first time included.
//   - to: the first time excluded.
//
// Returns:
//   - []forecast.Reading: the readings, oldest first.
//   - error: a failed query.
func (h powerHistory) Power(ctx context.Context, server string, from, to time.Time) ([]forecast.Reading, error) {
	points, err := h.store.Samples(ctx, store.Span{From: from, To: to, Server: server, Limit: mostReadings})
	if err != nil {
		return nil, fmt.Errorf("power history: %w", err)
	}

	readings := make([]forecast.Reading, 0, len(points))

	for _, point := range points {
		if point.PowerWatts != nil {
			readings = append(readings, forecast.Reading{Time: point.Time, Watts: *point.PowerWatts})
		}
	}

	return readings, nil
}
