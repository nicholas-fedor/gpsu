// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package linalg

import "testing"

// BenchmarkDot measures a dot product over a day of 10 s ticks.
func BenchmarkDot(b *testing.B) {
	a, c := make([]float64, 8640), make([]float64, 8640)
	for i := range a {
		a[i], c[i] = float64(i), float64(i%7)
	}

	for b.Loop() {
		_ = Dot(a, c)
	}
}

// BenchmarkLeastSquaresAdd measures adding one row of eight unknowns. A
// pass over a year of 5-minute rollups adds about 105,000.
func BenchmarkLeastSquaresAdd(b *testing.B) {
	fit := NewLeastSquares(8)
	row := []float64{1, 2, 3, 4, 5, 6, 7, 8}

	for b.Loop() {
		_ = fit.Add(row, 1)
	}
}
