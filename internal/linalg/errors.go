// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package linalg

import "errors"

// Errors of the linear algebra.
var (
	// ErrShape reports matrices or vectors whose sizes do not fit together.
	ErrShape = errors.New("linalg: sizes do not fit")

	// ErrNotPositive reports a matrix that is not positive definite.
	ErrNotPositive = errors.New("linalg: the matrix is not positive definite")

	// ErrRank reports a least-squares problem whose columns are not
	// independent enough to solve.
	ErrRank = errors.New("linalg: the columns are not independent")
)
