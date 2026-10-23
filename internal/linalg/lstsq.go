// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package linalg

import (
	"fmt"
	"math"
)

// LeastSquares solves a least-squares problem one row at a time. It keeps
// the upper triangular factor R of a QR decomposition and rotates each new
// row into it with Givens rotations. Memory stays n² however many rows it
// sees. Unlike the normal equations, it never squares the problem's
// condition number.
type LeastSquares struct {
	// r is the upper triangular factor, stored by rows.
	r []float64

	// qtb is Qᵀ·b, the right side rotated with the rows.
	qtb []float64

	// residual is the sum of squared residuals so far.
	residual float64

	// n is how many unknowns there are.
	n int

	// rows is how many rows were added.
	rows int
}

// rankTolerance is how small a pivot of R may be, relative to the largest,
// before the columns count as dependent.
const rankTolerance = 1e-10

// NewLeastSquares returns an empty problem.
//
// Parameters:
//   - n: how many unknowns. It is at least 1.
//
// Returns:
//   - *LeastSquares: the problem.
func NewLeastSquares(n int) *LeastSquares {
	return &LeastSquares{r: make([]float64, n*n), qtb: make([]float64, n), residual: 0, n: n, rows: 0}
}

// Add adds one row: x·β ≈ y.
//
// Parameters:
//   - x: the row's inputs, one for each unknown.
//   - y: the row's target.
//
// Returns:
//   - error: [ErrShape] when x does not fit.
func (l *LeastSquares) Add(x []float64, y float64) error {
	return l.AddWeighted(x, y, 1)
}

// AddWeighted adds one row with a weight. A weight of 2 counts the row as
// much as two copies of it.
//
// Parameters:
//   - x: the row's inputs, one for each unknown.
//   - y: the row's target.
//   - weight: how much the row counts. A weight of 0 or less adds nothing.
//
// Returns:
//   - error: [ErrShape] when x does not fit.
func (l *LeastSquares) AddWeighted(x []float64, y, weight float64) error {
	if len(x) != l.n {
		return fmt.Errorf("%w: a row of %d for %d unknowns", ErrShape, len(x), l.n)
	}

	if weight <= 0 {
		return nil
	}

	scale := math.Sqrt(weight)
	row := make([]float64, l.n)

	for i, value := range x {
		row[i] = value * scale
	}

	target := y * scale

	for k := range l.n {
		if row[k] == 0 {
			continue
		}

		pivot := &l.r[k*l.n+k]
		radius := math.Hypot(*pivot, row[k])
		c, s := *pivot/radius, row[k]/radius

		*pivot = radius

		for j := k + 1; j < l.n; j++ {
			upper := l.r[k*l.n+j]

			l.r[k*l.n+j] = c*upper + s*row[j]
			row[j] = c*row[j] - s*upper
		}

		l.qtb[k], target = c*l.qtb[k]+s*target, c*target-s*l.qtb[k]
	}

	l.residual += target * target
	l.rows++

	return nil
}

// Residual returns the sum of squared residuals of the best fit so far.
//
// Returns:
//   - float64: the sum.
func (l *LeastSquares) Residual() float64 {
	return l.residual
}

// Rows returns how many rows were added.
//
// Returns:
//   - int: the rows.
func (l *LeastSquares) Rows() int {
	return l.rows
}

// Solve returns the β that best fits the rows so far.
//
// Returns:
//   - []float64: β.
//   - error: [ErrRank] when the rows do not pin down every unknown.
func (l *LeastSquares) Solve() ([]float64, error) {
	var largest float64

	for k := range l.n {
		largest = max(largest, math.Abs(l.r[k*l.n+k]))
	}

	beta := make([]float64, l.n)

	for k := l.n - 1; k >= 0; k-- {
		pivot := l.r[k*l.n+k]
		if largest == 0 || math.Abs(pivot) <= rankTolerance*largest {
			return nil, fmt.Errorf("%w: unknown %d", ErrRank, k)
		}

		sum := l.qtb[k] - Dot(l.r[k*l.n+k+1:k*l.n+l.n], beta[k+1:])

		beta[k] = sum / pivot
	}

	return beta, nil
}
