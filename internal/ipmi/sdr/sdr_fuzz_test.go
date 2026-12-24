// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package sdr

import (
	"errors"
	"math"
	"testing"

	"github.com/nicholas-fedor/gpsu/internal/util"
)

// FuzzParseFullSensor covers Full Sensor Records from a BMC.
//
// The seed corpus is a record with every field set and a record with an
// empty name. Parsing must never panic. Every failure must wrap
// [ErrMalformedRecord]. A parsed record must survive Marshal and a second
// parse unchanged. A raw reading must convert to a finite number or not at all.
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

		for raw := range math.MaxUint8 + 1 {
			value, ok := sensor.Factors.Convert(uint8(raw))
			if ok && !util.Finite(value) {
				t.Fatalf("raw reading %d converts to %g with %+v", raw, value, sensor.Factors)
			}
		}
	})
}
