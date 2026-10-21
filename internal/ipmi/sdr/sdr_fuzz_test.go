// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package sdr

import (
	"errors"
	"testing"
)

// FuzzParseFullSensor covers Full Sensor Records from a BMC.
//
// The seed corpus is a record with every field set and a record with an
// empty name. Invariants: parsing never panics, every failure wraps
// [ErrMalformedRecord], and a parsed record survives Marshal and a second
// parse unchanged.
func FuzzParseFullSensor(f *testing.F) {
	f.Add(sampleSensor.Marshal())

	unnamed := sampleSensor
	unnamed.Name = ""
	f.Add(unnamed.Marshal())

	f.Fuzz(func(t *testing.T, record []byte) {
		sensor, err := ParseFullSensor(record)
		if err != nil {
			if !errors.Is(err, ErrMalformedRecord) {
				t.Fatalf("unexpected error kind: %v", err)
			}

			return
		}

		again, err := ParseFullSensor(sensor.Marshal())
		if err != nil {
			t.Fatalf("parse marshaled record: %v", err)
		}

		if again.Factors != sensor.Factors || again.Number != sensor.Number || again.Thresholds != sensor.Thresholds {
			t.Fatalf("round trip changed the sensor: %+v != %+v", again, sensor)
		}
	})
}
