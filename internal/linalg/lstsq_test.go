// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package linalg

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLeastSquaresExact covers rows a line fits exactly. The fit finds the
// line. The residual is zero.
func TestLeastSquaresExact(t *testing.T) {
	t.Parallel()

	fit := NewLeastSquares(2)
	for x := range 10 {
		require.NoError(t, fit.Add([]float64{1, float64(x)}, 3+0.5*float64(x)))
	}

	beta, err := fit.Solve()
	require.NoError(t, err)
	assert.InDeltaSlice(t, []float64{3, 0.5}, beta, 1e-12)
	assert.InDelta(t, 0, fit.Residual(), 1e-20)
	assert.Equal(t, 10, fit.Rows())
}

// TestLeastSquaresNoisy covers rows with noise. The fit matches the normal
// equations solved with Cholesky. Its residual is the sum of the squared
// errors of that fit.
func TestLeastSquaresNoisy(t *testing.T) {
	t.Parallel()

	fit := NewLeastSquares(3)
	normal := NewMatrix(3, 3)
	right := make([]float64, 3)

	rows, targets := make([][]float64, 0, 50), make([]float64, 0, 50)

	for i := range 50 {
		x := []float64{1, math.Sin(float64(i)), float64(i % 7)}
		y := 2 - x[1] + 0.25*x[2] + 0.1*math.Cos(float64(3*i))

		require.NoError(t, fit.Add(x, y))

		rows, targets = append(rows, x), append(targets, y)

		for j := range 3 {
			Axpy(x[j], x, normal.Row(j))
			right[j] += x[j] * y
		}
	}

	beta, err := fit.Solve()
	require.NoError(t, err)

	factor, err := Factor(normal)
	require.NoError(t, err)

	want, err := factor.Solve(right)
	require.NoError(t, err)
	assert.InDeltaSlice(t, want, beta, 1e-9)

	var residual float64
	for i, x := range rows {
		residual += math.Pow(Dot(x, beta)-targets[i], 2)
	}

	assert.InDelta(t, residual, fit.Residual(), 1e-9)
}

// TestLeastSquaresWeights covers weighted rows. A row of weight 2 counts as
// two copies. A row of weight 0 adds nothing. A row that does not fit is
// refused.
func TestLeastSquaresWeights(t *testing.T) {
	t.Parallel()

	weighted, copies := NewLeastSquares(1), NewLeastSquares(1)

	require.NoError(t, weighted.AddWeighted([]float64{1}, 1, 2))
	require.NoError(t, weighted.AddWeighted([]float64{1}, 4, 1))
	require.NoError(t, weighted.AddWeighted([]float64{1}, 100, 0))

	for _, y := range []float64{1, 1, 4} {
		require.NoError(t, copies.Add([]float64{1}, y))
	}

	a, err := weighted.Solve()
	require.NoError(t, err)

	b, err := copies.Solve()
	require.NoError(t, err)
	assert.InDeltaSlice(t, b, a, 1e-12)
	assert.InDelta(t, 2.0, a[0], 1e-12)
	assert.Equal(t, 2, weighted.Rows())

	require.ErrorIs(t, weighted.Add([]float64{1, 2}, 3), ErrShape)
}

// TestLeastSquaresRank covers rows that cannot pin down every unknown. Two
// equal columns are refused. So is a problem with no rows.
func TestLeastSquaresRank(t *testing.T) {
	t.Parallel()

	fit := NewLeastSquares(2)
	for x := range 5 {
		require.NoError(t, fit.Add([]float64{float64(x), float64(x)}, float64(x)))
	}

	_, err := fit.Solve()
	require.ErrorIs(t, err, ErrRank)

	_, err = NewLeastSquares(2).Solve()
	require.ErrorIs(t, err, ErrRank)
}
