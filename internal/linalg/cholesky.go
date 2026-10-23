// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package linalg

import (
	"fmt"
	"math"
)

// Cholesky is the factor L of a symmetric positive definite matrix A, with
// A = L·Lᵀ and L lower triangular.
type Cholesky struct {
	// lower is L. Only its lower triangle is used.
	lower *Matrix

	// ridge is what was added to A's diagonal before it factored.
	ridge float64
}

// Ridge limits for [FactorRidge].
const (
	// firstRidge is the first ridge tried, as a share of A's mean diagonal.
	firstRidge = 1e-12

	// ridgeGrowth is how much each later try grows the ridge.
	ridgeGrowth = 100

	// ridgeTries is how many ridges [FactorRidge] tries. The last is 1 % of
	// A's mean diagonal. A larger one would hide a matrix that is truly not
	// positive definite.
	ridgeTries = 6
)

// Factor factors a symmetric positive definite matrix. It reads only the
// lower triangle.
//
// Parameters:
//   - a: the matrix. It is square.
//
// Returns:
//   - Cholesky: the factor.
//   - error: [ErrShape] for a matrix that is not square, or
//     [ErrNotPositive].
func Factor(a *Matrix) (Cholesky, error) {
	if a.rows != a.cols {
		return Cholesky{}, fmt.Errorf("%w: %dx%d is not square", ErrShape, a.rows, a.cols)
	}

	n := a.rows
	lower := NewMatrix(n, n)

	for j := range n {
		sum := a.At(j, j) - Dot(lower.Row(j)[:j], lower.Row(j)[:j])
		if sum <= 0 || math.IsNaN(sum) {
			return Cholesky{}, fmt.Errorf("%w: pivot %d is %g", ErrNotPositive, j, sum)
		}

		diagonal := math.Sqrt(sum)
		lower.Set(j, j, diagonal)

		for i := j + 1; i < n; i++ {
			lower.Set(i, j, (a.At(i, j)-Dot(lower.Row(i)[:j], lower.Row(j)[:j]))/diagonal)
		}
	}

	return Cholesky{lower: lower, ridge: 0}, nil
}

// FactorRidge factors a symmetric matrix that should be positive definite
// but may be nearly singular. When it does not factor, it adds a small ridge
// to the diagonal and tries again with a larger one each time.
//
// Parameters:
//   - a: the matrix. It is square.
//
// Returns:
//   - Cholesky: the factor. Its [Cholesky.Ridge] says what was added.
//   - error: [ErrShape] for a matrix that is not square, or [ErrNotPositive]
//     when no ridge helps.
func FactorRidge(a *Matrix) (Cholesky, error) {
	factor, err := Factor(a)
	if err == nil {
		return factor, nil
	}

	if a.rows != a.cols {
		return Cholesky{}, err
	}

	var trace float64

	for i := range a.rows {
		trace += math.Abs(a.At(i, i))
	}

	scale := max(trace/float64(max(a.rows, 1)), 1)
	ridge := firstRidge * scale

	for range ridgeTries {
		ridged := a.Clone()
		for i := range a.rows {
			ridged.Set(i, i, a.At(i, i)+ridge)
		}

		factor, err = Factor(ridged)
		if err == nil {
			factor.ridge = ridge

			return factor, nil
		}

		ridge *= ridgeGrowth
	}

	return Cholesky{}, err
}

// Ridge returns what was added to the diagonal before the matrix factored.
//
// Returns:
//   - float64: the ridge, or 0 when none was needed.
func (c Cholesky) Ridge() float64 {
	return c.ridge
}

// Solve returns x with A·x = b.
//
// Parameters:
//   - b: the right side. It has one element for each row of A.
//
// Returns:
//   - []float64: x.
//   - error: [ErrShape] when b does not fit.
func (c Cholesky) Solve(b []float64) ([]float64, error) {
	n := c.lower.rows
	if len(b) != n {
		return nil, fmt.Errorf("%w: a vector of %d for a %dx%d matrix", ErrShape, len(b), n, n)
	}

	y := make([]float64, n)
	for i, value := range b {
		y[i] = (value - Dot(c.lower.Row(i)[:i], y[:i])) / c.lower.At(i, i)
	}

	x := make([]float64, n)
	for i := n - 1; i >= 0; i-- {
		sum := y[i]
		for k := i + 1; k < n; k++ {
			sum -= c.lower.At(k, i) * x[k]
		}

		x[i] = sum / c.lower.At(i, i)
	}

	return x, nil
}
