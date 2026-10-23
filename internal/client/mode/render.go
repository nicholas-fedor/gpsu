// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package mode

import (
	"fmt"
	"io"
	"strconv"

	"github.com/nicholas-fedor/gpsu/internal/defaults"
)

// Write says what changed. It writes times in the local time zone.
//
// Parameters:
//   - out: where it goes.
//   - result: what changed.
//
// Returns:
//   - error: a failure to write.
func Write(out io.Writer, result Result) error {
	until := result.Until.Local().Format("15:04")

	var text string

	switch {
	case result.Server == "":
		text = "Every server's fans are with the iDRAC for " + defaults.Label(result.For) + "."
	case result.Mode == ModeCurve:
		text = result.Server + " follows its curve again."
	case result.Mode == ModeIDRAC:
		text = result.Server + "'s fans are with the iDRAC until " + until + "."
	default:
		text = result.Server + "'s fans run at " + percentText(result.Percent) + " until " + until + "."
	}

	_, err := fmt.Fprintln(out, text)
	if err != nil {
		return fmt.Errorf("write mode: %w", err)
	}

	return nil
}

// percentText writes a speed. One example is "40%".
//
// Parameters:
//   - percent: the speed.
//
// Returns:
//   - string: the text.
func percentText(percent float64) string {
	return strconv.FormatFloat(percent, 'f', -1, 64) + "%"
}
