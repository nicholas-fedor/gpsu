// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package forecast

import (
	"testing"
	"time"
)

// BenchmarkFind measures finding a week's recurring load in readings 5 s
// apart: 120,960 readings with an hourly job. The service runs it for each
// anticipating server every hour.
func BenchmarkFind(b *testing.B) {
	every := []int{0, 1, 2, 3, 4, 5, 6}
	loads := make([]load, 0, 24)

	for hour := range 24 {
		loads = append(loads, load{
			days: every, start: time.Duration(hour)*time.Hour + time.Minute,
			length: 7 * time.Minute, watts: 22,
		})
	}

	readings := readingsOf(7, loads...)

	b.ReportAllocs()

	for b.Loop() {
		_ = Find(readings)
	}
}
