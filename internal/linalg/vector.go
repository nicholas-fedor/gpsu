// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package linalg

// lanes is how many sums [Dot] keeps at once. Separate sums let the CPU
// overlap the additions.
const lanes = 4

// Dot returns the dot product of two vectors of the same length.
//
// Parameters:
//   - a: the first vector.
//   - b: the second vector. It is at least as long as a.
//
// Returns:
//   - float64: the sum of a[i]·b[i].
func Dot(a, b []float64) float64 {
	b = b[:len(a)]

	var s0, s1, s2, s3 float64

	i := 0
	for ; i+lanes <= len(a); i += lanes {
		s0 += a[i] * b[i]
		s1 += a[i+1] * b[i+1]
		s2 += a[i+2] * b[i+2]
		s3 += a[i+3] * b[i+3]
	}

	for ; i < len(a); i++ {
		s0 += a[i] * b[i]
	}

	return (s0 + s1) + (s2 + s3)
}

// Axpy adds a multiple of one vector to another.
//
// Parameters:
//   - alpha: the multiple.
//   - x: the vector to add.
//   - y: the vector added to. It is at least as long as x.
func Axpy(alpha float64, x, y []float64) {
	y = y[:len(x)]

	for i, value := range x {
		y[i] += alpha * value
	}
}

// Scale multiplies a vector in place.
//
// Parameters:
//   - alpha: the factor.
//   - x: the vector.
func Scale(alpha float64, x []float64) {
	for i := range x {
		x[i] *= alpha
	}
}
