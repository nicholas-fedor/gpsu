// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package sdr

import (
	"context"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// Reading is a Get Sensor Reading response. IPMI v2.0 rev 1.1 §35.14,
// Table 35-15.
type Reading struct {
	// Raw is the raw reading byte.
	Raw uint8

	// Thresholds is the threshold comparison status: bit 5 at or above upper
	// non-recoverable down to bit 0 at or below lower non-critical.
	Thresholds uint8

	// EventsEnabled reports that the sensor generates event messages.
	EventsEnabled bool

	// ScanningEnabled reports that the sensor is being scanned.
	ScanningEnabled bool

	// Unavailable reports a reading or state the BMC cannot provide. An absent
	// entity is one example.
	Unavailable bool
}

// CmdGetSensorReading is Get Sensor Reading. IPMI v2.0 rev 1.1 §35.14,
// Table G-1.
const CmdGetSensorReading uint8 = 0x2D

// Get Sensor Reading response layout. IPMI v2.0 rev 1.1 Table 35-15.
const (
	// readingMinLength is the reading and status bytes.
	readingMinLength = 2

	// eventsEnabledBit, scanningEnabledBit, and unavailableBit are the status
	// byte's flags.
	eventsEnabledBit, scanningEnabledBit, unavailableBit = 0x80, 0x40, 0x20

	// thresholdStatusMask keeps the six threshold comparison bits.
	thresholdStatusMask = 0x3F
)

// GetSensorReading reads one sensor.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session that carries the request.
//   - number: the sensor number.
//
// Returns:
//   - Reading: the reading.
//   - error: a send or completion code error, or [ErrMalformedRecord] for a
//     short response.
func GetSensorReading(ctx context.Context, sender ipmi.Sender, number uint8) (Reading, error) {
	data, err := ipmi.Do(ctx, sender, ipmi.Request{
		Data:    []byte{number},
		NetFn:   ipmi.NetFnSensorEvent,
		Command: CmdGetSensorReading,
	})
	if err != nil {
		return Reading{}, fmt.Errorf("get sensor reading 0x%02X: %w", number, err)
	}

	if len(data) < readingMinLength {
		return Reading{}, fmt.Errorf("%w: %d-byte sensor reading", ErrMalformedRecord, len(data))
	}

	reading := Reading{
		Raw:             data[0],
		Thresholds:      0,
		EventsEnabled:   data[1]&eventsEnabledBit != 0,
		ScanningEnabled: data[1]&scanningEnabledBit != 0,
		Unavailable:     data[1]&unavailableBit != 0,
	}

	if len(data) > readingMinLength {
		reading.Thresholds = data[readingMinLength] & thresholdStatusMask
	}

	return reading, nil
}

// Valid reports whether the reading holds a current value: the sensor is
// scanned and the reading is available.
//
// Returns:
//   - bool: true for a usable reading.
func (r Reading) Valid() bool {
	return r.ScanningEnabled && !r.Unavailable
}

// Value converts a reading of this sensor to its units.
//
// Parameters:
//   - reading: the sensor's reading.
//
// Returns:
//   - float64: the value in [FullSensor.Unit].
//   - bool: false when the reading is not valid or cannot be converted.
func (s FullSensor) Value(reading Reading) (float64, bool) {
	if !reading.Valid() {
		return 0, false
	}

	return s.Factors.Convert(reading.Raw)
}
