// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/boombuler/barcode/qr"
)

// QR code drawing.
const (
	// qrQuietZone is the empty border around a QR code, in modules. ISO/IEC
	// 18004 asks for four.
	qrQuietZone = 4

	// qrDarkBelow is the red level below which a module is dark. The encoder
	// draws only black and white.
	qrDarkBelow = 0x8000
)

// qrPath encodes text as a QR code. It returns an SVG path that draws each
// row's run of dark modules as one rectangle a module high. The code uses
// error correction level M.
//
// Parameters:
//   - text: the text, such as a key URI.
//
// Returns:
//   - string: the path's d attribute.
//   - int: the code's width in modules with its quiet zone.
//   - error: text too long for a QR code.
func qrPath(text string) (string, int, error) {
	code, err := qr.Encode(text, qr.M, qr.Auto)
	if err != nil {
		return "", 0, fmt.Errorf("ui: encode the QR code: %w", err)
	}

	bounds := code.Bounds()
	dark := func(column, row int) bool {
		red, _, _, _ := code.At(column, row).RGBA()

		return red < qrDarkBelow
	}

	var path strings.Builder

	for row := bounds.Min.Y; row < bounds.Max.Y; row++ {
		column := bounds.Min.X

		for column < bounds.Max.X {
			if !dark(column, row) {
				column++

				continue
			}

			start := column
			for column < bounds.Max.X && dark(column, row) {
				column++
			}

			run := strconv.Itoa(column - start)
			path.WriteString("M" + strconv.Itoa(start+qrQuietZone) + " " + strconv.Itoa(row+qrQuietZone) +
				"h" + run + "v1h-" + run + "z")
		}
	}

	return path.String(), bounds.Dx() + 2*qrQuietZone, nil
}
