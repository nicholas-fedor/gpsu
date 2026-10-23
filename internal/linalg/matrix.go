// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package linalg

import "fmt"

// Matrix is a dense matrix stored by rows.
type Matrix struct {
	// data holds the elements row after row.
	data []float64

	// rows is how many rows it has.
	rows int

	// cols is how many columns it has.
	cols int
}

// NewMatrix returns a matrix of zeros.
//
// Parameters:
//   - rows: how many rows.
//   - cols: how many columns.
//
// Returns:
//   - *Matrix: the matrix.
func NewMatrix(rows, cols int) *Matrix {
	return &Matrix{data: make([]float64, rows*cols), rows: rows, cols: cols}
}

// FromRows returns a matrix with the given rows.
//
// Parameters:
//   - rows: the rows. Each has the same length.
//
// Returns:
//   - *Matrix: the matrix.
//   - error: [ErrShape] for rows of different lengths.
func FromRows(rows [][]float64) (*Matrix, error) {
	if len(rows) == 0 {
		return NewMatrix(0, 0), nil
	}

	m := NewMatrix(len(rows), len(rows[0]))

	for i, row := range rows {
		if len(row) != m.cols {
			return nil, fmt.Errorf("%w: row %d has %d columns, not %d", ErrShape, i, len(row), m.cols)
		}

		copy(m.Row(i), row)
	}

	return m, nil
}

// Identity returns an identity matrix.
//
// Parameters:
//   - n: its size.
//
// Returns:
//   - *Matrix: the matrix.
func Identity(n int) *Matrix {
	m := NewMatrix(n, n)
	for i := range n {
		m.data[i*n+i] = 1
	}

	return m
}

// Mul returns the product of two matrices.
//
// Parameters:
//   - a: the left matrix.
//   - b: the right matrix. It has as many rows as a has columns.
//
// Returns:
//   - *Matrix: a·b.
//   - error: [ErrShape] when the sizes do not fit.
func Mul(a, b *Matrix) (*Matrix, error) {
	if a.cols != b.rows {
		return nil, fmt.Errorf("%w: %dx%d times %dx%d", ErrShape, a.rows, a.cols, b.rows, b.cols)
	}

	product := NewMatrix(a.rows, b.cols)

	for i := range a.rows {
		out := product.Row(i)

		for k, value := range a.Row(i) {
			Axpy(value, b.Row(k), out)
		}
	}

	return product, nil
}

// At returns an element.
//
// Parameters:
//   - i: its row.
//   - j: its column.
//
// Returns:
//   - float64: the element.
func (m *Matrix) At(i, j int) float64 {
	return m.data[i*m.cols+j]
}

// Clone returns a copy that shares nothing with the matrix.
//
// Returns:
//   - *Matrix: the copy.
func (m *Matrix) Clone() *Matrix {
	return &Matrix{data: append([]float64(nil), m.data...), rows: m.rows, cols: m.cols}
}

// Cols returns how many columns the matrix has.
//
// Returns:
//   - int: the columns.
func (m *Matrix) Cols() int {
	return m.cols
}

// MulVec returns the matrix times a vector.
//
// Parameters:
//   - x: the vector. It has as many elements as the matrix has columns.
//
// Returns:
//   - []float64: m·x.
//   - error: [ErrShape] when the sizes do not fit.
func (m *Matrix) MulVec(x []float64) ([]float64, error) {
	if len(x) != m.cols {
		return nil, fmt.Errorf("%w: %dx%d times a vector of %d", ErrShape, m.rows, m.cols, len(x))
	}

	out := make([]float64, m.rows)
	for i := range m.rows {
		out[i] = Dot(m.Row(i), x)
	}

	return out, nil
}

// Row returns a row. Changing it changes the matrix.
//
// Parameters:
//   - i: the row.
//
// Returns:
//   - []float64: the row.
func (m *Matrix) Row(i int) []float64 {
	return m.data[i*m.cols : (i+1)*m.cols]
}

// Rows returns how many rows the matrix has.
//
// Returns:
//   - int: the rows.
func (m *Matrix) Rows() int {
	return m.rows
}

// Set changes an element.
//
// Parameters:
//   - i: its row.
//   - j: its column.
//   - value: the new value.
func (m *Matrix) Set(i, j int, value float64) {
	m.data[i*m.cols+j] = value
}

// Transpose returns the matrix with rows and columns swapped.
//
// Returns:
//   - *Matrix: the transpose.
func (m *Matrix) Transpose() *Matrix {
	t := NewMatrix(m.cols, m.rows)

	for i := range m.rows {
		for j := range m.cols {
			t.data[j*m.rows+i] = m.data[i*m.cols+j]
		}
	}

	return t
}
