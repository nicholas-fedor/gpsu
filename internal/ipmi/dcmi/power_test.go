// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dcmi

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPowerReadingRoundTrip covers every field of Table 6-16 through
// MarshalPowerReading and ParsePowerReading.
func TestPowerReadingRoundTrip(t *testing.T) {
	t.Parallel()

	reading := PowerReading{
		Period: 3600 * time.Second, Timestamp: 1_800_000_000,
		Current: 112, Minimum: 98, Maximum: 180, Average: 115, Active: true,
	}

	data := MarshalPowerReading(reading)
	assert.Equal(t, GroupExtension, data[0])

	parsed, err := ParsePowerReading(data)
	require.NoError(t, err)
	assert.Equal(t, reading, parsed)
}

// TestParsePowerReadingGolden covers response bytes laid out by hand. The
// reading is 112 W now and 115 W on average. It ranges from a 98 W minimum to
// a 180 W maximum over a one-hour period. The measurement is active.
func TestParsePowerReadingGolden(t *testing.T) {
	t.Parallel()

	parsed, err := ParsePowerReading([]byte{
		0xDC, 0x70, 0x00, 0x62, 0x00, 0xB4, 0x00, 0x73, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x80, 0xEE, 0x36, 0x00, 0x40,
	})
	require.NoError(t, err)

	assert.Equal(t, PowerReading{
		Period: time.Hour, Timestamp: 0, Current: 112, Minimum: 98, Maximum: 180, Average: 115, Active: true,
	}, parsed)
}

// TestParsePowerReadingRejects covers a short response and another group
// extension.
func TestParsePowerReadingRejects(t *testing.T) {
	t.Parallel()

	_, err := ParsePowerReading([]byte{0xDC, 0x70})
	require.ErrorIs(t, err, ErrMalformedResponse)

	data := MarshalPowerReading(PowerReading{})
	data[0] = 0x00

	_, err = ParsePowerReading(data)
	require.ErrorIs(t, err, ErrMalformedResponse)
}
