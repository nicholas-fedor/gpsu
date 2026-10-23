// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package linalg

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mustRows returns a matrix a test spells out.
//
// Parameters:
//   - t: the test.
//   - rows: the rows.
//
// Returns:
//   - *Matrix: the matrix.
func mustRows(t *testing.T, rows [][]float64) *Matrix {
	t.Helper()

	m, err := FromRows(rows)
	require.NoError(t, err)

	return m
}

// TestMatrix covers building and reading matrices. Rows are views. A clone
// shares nothing. Ragged rows are refused.
func TestMatrix(t *testing.T) {
	t.Parallel()

	m := mustRows(t, [][]float64{{1, 2, 3}, {4, 5, 6}})
	assert.Equal(t, 2, m.Rows())
	assert.Equal(t, 3, m.Cols())
	assert.InDelta(t, 6.0, m.At(1, 2), 0)

	clone := m.Clone()
	m.Row(0)[0] = 9
	m.Set(1, 1, 7)
	assert.InDelta(t, 9.0, m.At(0, 0), 0)
	assert.InDelta(t, 7.0, m.At(1, 1), 0)
	assert.InDelta(t, 1.0, clone.At(0, 0), 0)

	transposed := clone.Transpose()
	assert.Equal(t, 3, transposed.Rows())
	assert.InDelta(t, 4.0, transposed.At(0, 1), 0)

	_, err := FromRows([][]float64{{1, 2}, {3}})
	require.ErrorIs(t, err, ErrShape)

	empty, err := FromRows(nil)
	require.NoError(t, err)
	assert.Equal(t, 0, empty.Rows())

	identity := Identity(3)
	assert.InDelta(t, 1.0, identity.At(2, 2), 0)
	assert.InDelta(t, 0.0, identity.At(2, 1), 0)
}

// TestMul covers products of matrices and of a matrix and a vector. Sizes
// that do not fit are refused.
func TestMul(t *testing.T) {
	t.Parallel()

	a := mustRows(t, [][]float64{{1, 2}, {3, 4}, {5, 6}})
	b := mustRows(t, [][]float64{{1, 0, 2}, {0, 1, -1}})

	product, err := Mul(a, b)
	require.NoError(t, err)
	assert.Equal(t, mustRows(t, [][]float64{{1, 2, 0}, {3, 4, 2}, {5, 6, 4}}), product)

	_, err = Mul(a, a)
	require.ErrorIs(t, err, ErrShape)

	v, err := a.MulVec([]float64{1, -1})
	require.NoError(t, err)
	assert.Equal(t, []float64{-1, -1, -1}, v)

	_, err = a.MulVec([]float64{1})
	require.ErrorIs(t, err, ErrShape)
}
