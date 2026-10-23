// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package linalg

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestDot covers dot products of every length up to a few lanes. Each
// matches a plain loop. A longer b is cut to a's length.
func TestDot(t *testing.T) {
	t.Parallel()

	for n := range 11 {
		a, b := make([]float64, n), make([]float64, n+2)

		var want float64

		for i := range n {
			a[i], b[i] = float64(i+1), float64(2*i-3)
			want += a[i] * b[i]
		}

		assert.InDelta(t, want, Dot(a, b), 1e-12, "%+v", n)
	}
}

// TestAxpyScale covers adding a multiple of one vector to another and
// scaling one in place.
func TestAxpyScale(t *testing.T) {
	t.Parallel()

	y := []float64{1, 2, 3}
	Axpy(2, []float64{1, 1}, y)
	assert.Equal(t, []float64{3, 4, 3}, y)

	Scale(-0.5, y)
	assert.Equal(t, []float64{-1.5, -2, -1.5}, y)
}
