// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dcmi

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// PowerReading is a Get Power Reading response in System Power Statistics
// mode. DCMI v1.5 §6.6.1, Table 6-16.
type PowerReading struct {
	// Period is the time over which the minimum, maximum, and average were
	// collected.
	Period time.Duration

	// Timestamp is the BMC's IPMI timestamp of the reading, in seconds.
	Timestamp uint32

	// Current is the current power in watts.
	Current uint16

	// Minimum is the minimum power over the period in watts.
	Minimum uint16

	// Maximum is the maximum power over the period in watts.
	Maximum uint16

	// Average is the average power over the period in watts.
	Average uint16

	// Active reports that a power measurement is available. When false the
	// wattages are not meaningful.
	Active bool
}

// DCMI command values. DCMI v1.5 §6.6.1, Table 6-16.
const (
	// GroupExtension is the DCMI group extension identification byte.
	GroupExtension uint8 = 0xDC

	// CmdGetPowerReading is Get Power Reading.
	CmdGetPowerReading uint8 = 0x02

	// modeSystemPowerStatistics asks for the system power statistics.
	modeSystemPowerStatistics uint8 = 0x01

	// powerResponseLength is the response length after the completion code.
	powerResponseLength = 18

	// powerActiveBit marks an active power measurement.
	powerActiveBit = 0x40
)

// ErrMalformedResponse reports a DCMI response that does not follow its
// layout.
var ErrMalformedResponse = errors.New("dcmi: malformed response")

// GetPowerReading reads the system power statistics.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session that carries the request.
//
// Returns:
//   - PowerReading: the reading.
//   - error: a send or completion code error, or [ErrMalformedResponse].
func GetPowerReading(ctx context.Context, sender ipmi.Sender) (PowerReading, error) {
	data, err := ipmi.Do(ctx, sender, ipmi.Request{
		Data:    []byte{GroupExtension, modeSystemPowerStatistics, 0x00, 0x00},
		NetFn:   ipmi.NetFnGroupExtension,
		Command: CmdGetPowerReading,
	})
	if err != nil {
		return PowerReading{}, fmt.Errorf("get power reading: %w", err)
	}

	return ParsePowerReading(data)
}

// ParsePowerReading parses Get Power Reading response data.
//
// Parameters:
//   - data: the response data after the completion code.
//
// Returns:
//   - PowerReading: the reading.
//   - error: [ErrMalformedResponse] for a short response or another group
//     extension.
func ParsePowerReading(data []byte) (PowerReading, error) {
	if len(data) < powerResponseLength || data[0] != GroupExtension {
		return PowerReading{}, fmt.Errorf("%w: % X", ErrMalformedResponse, data)
	}

	return PowerReading{
		Period:    time.Duration(binary.LittleEndian.Uint32(data[13:17])) * time.Millisecond,
		Timestamp: binary.LittleEndian.Uint32(data[9:13]),
		Current:   binary.LittleEndian.Uint16(data[1:3]),
		Minimum:   binary.LittleEndian.Uint16(data[3:5]),
		Maximum:   binary.LittleEndian.Uint16(data[5:7]),
		Average:   binary.LittleEndian.Uint16(data[7:9]),
		Active:    data[17]&powerActiveBit != 0,
	}, nil
}

// MarshalPowerReading returns Get Power Reading response data for a reading.
// gpsu uses it in the fake BMC.
//
// Parameters:
//   - reading: the reading.
//
// Returns:
//   - []byte: the response data after the completion code.
func MarshalPowerReading(reading PowerReading) []byte {
	var data [powerResponseLength]byte

	data[0] = GroupExtension
	binary.LittleEndian.PutUint16(data[1:], reading.Current)
	binary.LittleEndian.PutUint16(data[3:], reading.Minimum)
	binary.LittleEndian.PutUint16(data[5:], reading.Maximum)
	binary.LittleEndian.PutUint16(data[7:], reading.Average)
	binary.LittleEndian.PutUint32(data[9:], reading.Timestamp)

	period := uint32(reading.Period / time.Millisecond) //nolint:gosec // A statistics period fits.
	binary.LittleEndian.PutUint32(data[13:], period)

	if reading.Active {
		data[17] = powerActiveBit
	}

	return data[:]
}
