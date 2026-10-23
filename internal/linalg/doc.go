// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package linalg holds the small dense linear algebra gpsu's thermal models
// need. Its matrices are a few rows and columns. It factors them with
// Cholesky. It solves least squares with QR built one row at a time by
// Givens rotations.
//
// The vector kernels [Dot], [Axpy], and [Scale] carry every long loop. A
// vector backend can replace them without changing their callers.
package linalg
