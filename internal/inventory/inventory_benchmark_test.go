// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory_test

import (
	"fmt"
	"testing"

	"github.com/nicholas-fedor/gpsu/internal/seal"
)

// fleetSizes are the fleets the benchmarks measure: one server, a rack, and
// a large site.
var fleetSizes = []int{1, 24, 100}

// BenchmarkList measures listing every server. The Servers page lists them
// on each request. The Overview's summary lists them on each reading of
// each server for each viewer.
func BenchmarkList(b *testing.B) {
	for _, size := range fleetSizes {
		b.Run(fmt.Sprintf("servers=%d", size), func(b *testing.B) {
			h := newHarness(b, seal.NewKeyring(keyOf(b, "a")))

			for i := range size {
				add(b, h, fmt.Sprintf("r%03d", i))
			}

			b.ReportAllocs()

			for b.Loop() {
				_, err := h.stock.List(b.Context())
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
