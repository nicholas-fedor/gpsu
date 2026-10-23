// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package linalg

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFactor covers factoring a positive definite matrix and solving with
// it. A·x gives back b. A matrix that is not positive definite or not square
// is refused. A vector that does not fit is refused.
func TestFactor(t *testing.T) {
	t.Parallel()

	a := mustRows(t, [][]float64{{4, 12, -16}, {12, 37, -43}, {-16, -43, 98}})

	factor, err := Factor(a)
	require.NoError(t, err)
	assert.Zero(t, factor.Ridge())

	b := []float64{1, 2, 3}
	x, err := factor.Solve(b)
	require.NoError(t, err)

	back, err := a.MulVec(x)
	require.NoError(t, err)
	assert.InDeltaSlice(t, b, back, 1e-9)

	_, err = factor.Solve([]float64{1})
	require.ErrorIs(t, err, ErrShape)

	_, err = Factor(mustRows(t, [][]float64{{1, 2}, {2, 1}}))
	require.ErrorIs(t, err, ErrNotPositive)

	_, err = Factor(NewMatrix(2, 3))
	require.ErrorIs(t, err, ErrShape)
}

// TestFactorRidge covers a matrix that is only semi-definite. A small ridge
// makes it factor and is reported. A matrix with a negative eigenvalue
// stays refused. A positive definite one needs no ridge.
func TestFactorRidge(t *testing.T) {
	t.Parallel()

	singular := mustRows(t, [][]float64{{1, 1}, {1, 1}})

	factor, err := FactorRidge(singular)
	require.NoError(t, err)
	assert.Positive(t, factor.Ridge())
	assert.Less(t, factor.Ridge(), 1e-3)

	_, err = FactorRidge(mustRows(t, [][]float64{{1, 0}, {0, -1e9}}))
	require.ErrorIs(t, err, ErrNotPositive, "no small ridge hides a large negative eigenvalue")

	_, err = FactorRidge(NewMatrix(1, 2))
	require.ErrorIs(t, err, ErrShape)

	plain, err := FactorRidge(Identity(2))
	require.NoError(t, err)
	assert.Zero(t, plain.Ridge())
}
