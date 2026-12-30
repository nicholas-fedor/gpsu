// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package sdr

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// Record is one SDR including its header.
type Record struct {
	// Data is the whole record.
	Data []byte

	// Header is the parsed header.
	Header Header
}

// reader walks the repository under one reservation. It shrinks its read
// size when the BMC cannot return as many bytes.
type reader struct {
	// sender carries the requests.
	sender ipmi.Sender

	// chunk is the number of bytes to ask for in one Get SDR.
	chunk int

	// reservation is the current reservation ID.
	reservation uint16

	// reservations counts how many reservations were made.
	reservations int
}

// SDR repository commands. IPMI v2.0 rev 1.1 Table G-1.
const (
	// CmdReserveRepository is Reserve SDR Repository. §33.11.
	CmdReserveRepository uint8 = 0x22

	// CmdGetSDR is Get SDR. §33.12.
	CmdGetSDR uint8 = 0x23
)

// Get SDR values. IPMI v2.0 rev 1.1 §33.12, Table 33-6.
const (
	// firstRecord asks for the first record.
	firstRecord uint16 = 0x0000

	// lastRecord marks the end of the repository in Next Record ID.
	lastRecord uint16 = 0xFFFF

	// getSDRRequestLength is the request data length.
	getSDRRequestLength = 6

	// nextIDLength is the Next Record ID that opens a response.
	nextIDLength = 2

	// reservationLength is the Reserve SDR Repository response length.
	reservationLength = 2

	// initialChunk is the first read size. It fits the 32-byte limit common
	// to BMC interfaces. Most records then arrive in two reads.
	initialChunk = 32

	// minChunk is the smallest read size tried before giving up.
	minChunk = 4

	// maxReservations bounds how many reservations one walk makes.
	maxReservations = 8

	// maxRecords bounds the walk. A looping Next Record ID then cannot hang
	// it.
	maxRecords = 1024

	// shrinkFactor divides a refused read size.
	shrinkFactor = 2
)

// Waits before a canceled reservation is renewed. Two clients that read the
// repository at once cancel each other's reservations. The waits let one of them
// finish. A whole walk takes an R730xd's iDRAC 2 to 5 s, and all waits of a walk
// add up to 5 to 10 s.
const (
	// firstWait is the longest wait before the first renewal. Each later one
	// is twice as long.
	firstWait = 250 * time.Millisecond

	// longestWait bounds how long the waits get.
	longestWait = 2 * time.Second
)

// ErrRepository reports a repository walk that cannot finish.
var ErrRepository = errors.New("sdr: repository read failed")

// Reserve reserves the SDR repository. IPMI v2.0 rev 1.1 §33.11, Table 33-5.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session that carries the request.
//
// Returns:
//   - uint16: the reservation ID.
//   - error: a send or completion code error, or [ErrMalformedRecord] for a
//     short response.
func Reserve(ctx context.Context, sender ipmi.Sender) (uint16, error) {
	data, err := ipmi.Do(ctx, sender, ipmi.Request{Data: nil, NetFn: ipmi.NetFnStorage, Command: CmdReserveRepository})
	if err != nil {
		return 0, fmt.Errorf("reserve SDR repository: %w", err)
	}

	if len(data) < reservationLength {
		return 0, fmt.Errorf("%w: %d-byte reservation", ErrMalformedRecord, len(data))
	}

	return binary.LittleEndian.Uint16(data), nil
}

// ReadRepository reads every record in the SDR repository. Another client that
// reads the repository at the same time can delay it by several seconds.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session that carries the requests.
//
// Returns:
//   - []Record: the records in repository order.
//   - error: a send or completion code error, [ErrRepository] for a walk that
//     cannot finish, [ErrMalformedRecord] for a bad response, or ctx's end.
func ReadRepository(ctx context.Context, sender ipmi.Sender) ([]Record, error) {
	walk := &reader{sender: sender, chunk: initialChunk, reservation: 0, reservations: 0}

	err := walk.reserve(ctx)
	if err != nil {
		return nil, err
	}

	var records []Record

	seen := map[uint16]bool{}

	for id := firstRecord; id != lastRecord; {
		if seen[id] || len(records) == maxRecords {
			return nil, fmt.Errorf("%w: record %d repeats or the repository exceeds %d records",
				ErrRepository, id, maxRecords)
		}

		seen[id] = true

		record, next, err := walk.record(ctx, id)
		if err != nil {
			return nil, err
		}

		records = append(records, record)
		id = next
	}

	return records, nil
}

// FullSensors parses the Full Sensor Records among records and skips every
// other type.
//
// Parameters:
//   - records: the repository's records.
//
// Returns:
//   - []FullSensor: the parsed sensors.
//   - error: [ErrMalformedRecord] for a full sensor record that does not
//     parse.
func FullSensors(records []Record) ([]FullSensor, error) {
	var sensors []FullSensor

	for _, record := range records {
		if record.Header.Type != TypeFullSensor {
			continue
		}

		sensor, err := ParseFullSensor(record.Data)
		if err != nil {
			return nil, err
		}

		sensors = append(sensors, sensor)
	}

	return sensors, nil
}

// getSDR sends one Get SDR. IPMI v2.0 rev 1.1 §33.12, Table 33-6.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - id: the record ID.
//   - offset: the offset into the record.
//   - count: the number of bytes to read.
//
// Returns:
//   - uint16: the next record ID.
//   - []byte: the bytes read.
//   - error: a send or completion code error, or [ErrMalformedRecord] for a
//     response with no data or more than asked for.
func (r *reader) getSDR(ctx context.Context, id uint16, offset, count int) (uint16, []byte, error) {
	var request [getSDRRequestLength]byte

	binary.LittleEndian.PutUint16(request[0:], r.reservation)
	binary.LittleEndian.PutUint16(request[2:], id)

	request[4], request[5] = byte(offset), byte(count) //nolint:gosec // Both are within a record's 255 bytes.

	data, err := ipmi.Do(ctx, r.sender, ipmi.Request{Data: request[:], NetFn: ipmi.NetFnStorage, Command: CmdGetSDR})
	if err != nil {
		return 0, nil, err //nolint:wrapcheck // read inspects the completion code and adds the context.
	}

	if len(data) <= nextIDLength || len(data)-nextIDLength > count {
		return 0, nil, fmt.Errorf("%w: Get SDR %d at %d returned %d bytes for %d",
			ErrMalformedRecord, id, offset, len(data)-nextIDLength, count)
	}

	return binary.LittleEndian.Uint16(data), data[nextIDLength:], nil
}

// read returns up to want bytes of a record. It retries with smaller reads or
// a new reservation as the BMC asks.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - id: the record ID.
//   - offset: the offset into the record.
//   - want: the most bytes wanted.
//
// Returns:
//   - uint16: the next record ID.
//   - []byte: the bytes read. There is at least one.
//   - error: a send or completion code error the retries cannot fix, or ctx's
//     end while waiting to reserve again.
func (r *reader) read(ctx context.Context, id uint16, offset, want int) (uint16, []byte, error) {
	for {
		count := min(want, r.chunk)

		next, data, err := r.getSDR(ctx, id, offset, count)
		if err == nil {
			return next, data, nil
		}

		var completion *ipmi.CompletionError

		if !errors.As(err, &completion) {
			return 0, nil, err
		}

		switch completion.Code {
		case ipmi.CompletionReservationInvalid:
			err = r.renew(ctx)
		case ipmi.CompletionCannotReturnBytes, ipmi.CompletionUnspecified, ipmi.CompletionRequestLengthInvalid:
			err = r.shrink(count, err)
		default:
			return 0, nil, fmt.Errorf("get SDR %d: %w", id, completion)
		}

		if err != nil {
			return 0, nil, err
		}
	}
}

// readRange reads length bytes of a record from offset and appends them to
// data. It takes as many reads as the BMC needs.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - id: the record ID.
//   - offset: the offset into the record.
//   - length: the number of bytes to read.
//   - data: the bytes read so far. New bytes are appended to them.
//
// Returns:
//   - uint16: the next record ID from the first read.
//   - []byte: data with the range appended.
//   - error: a read failure.
func (r *reader) readRange(ctx context.Context, id uint16, offset, length int, data []byte) (uint16, []byte, error) {
	var next uint16

	for done := 0; done < length; {
		nextID, part, err := r.read(ctx, id, offset+done, length-done)
		if err != nil {
			return 0, nil, err
		}

		if done == 0 {
			next = nextID
		}

		data = append(data, part...)

		done += len(part)
	}

	return next, data, nil
}

// record reads one record. It reads the header first and then the body.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - id: the record ID.
//
// Returns:
//   - Record: the record.
//   - uint16: the next record ID.
//   - error: a read failure.
func (r *reader) record(ctx context.Context, id uint16) (Record, uint16, error) {
	next, data, err := r.readRange(ctx, id, 0, HeaderLength, nil)
	if err != nil {
		return Record{}, 0, err
	}

	header, err := ParseHeader(data)
	if err != nil {
		return Record{}, 0, err
	}

	_, data, err = r.readRange(ctx, id, HeaderLength, int(header.Length), data)
	if err != nil {
		return Record{}, 0, err
	}

	return Record{Data: data, Header: header}, next, nil
}

// renew waits and then replaces a canceled reservation. The second half of each
// wait is random, so two readers don't keep canceling each other in step.
//
// Parameters:
//   - ctx: cancellation and deadline.
//
// Returns:
//   - error: [ErrRepository] past the limit of reservations, ctx's end while
//     waiting, or a Reserve failure.
func (r *reader) renew(ctx context.Context) error {
	if r.reservations == maxReservations {
		return fmt.Errorf("%w: the reservation was canceled %d times", ErrRepository, maxReservations)
	}

	half := min(firstWait<<(r.reservations-1), longestWait) / 2 //nolint:mnd // Half of the wait is random.

	timer := time.NewTimer(half + rand.N(half)) //nolint:gosec // The wait is no secret.
	defer timer.Stop()

	select {
	case <-timer.C:
	case <-ctx.Done():
		return fmt.Errorf("wait to reserve the SDR repository again: %w", ctx.Err())
	}

	return r.reserve(ctx)
}

// reserve takes a new reservation.
//
// Parameters:
//   - ctx: cancellation and deadline.
//
// Returns:
//   - error: a Reserve failure.
func (r *reader) reserve(ctx context.Context) error {
	reservation, err := Reserve(ctx, r.sender)
	if err != nil {
		return err
	}

	r.reservation = reservation
	r.reservations++

	return nil
}

// shrink halves the read size the BMC refused.
//
// Parameters:
//   - refused: the size of the refused read.
//   - cause: the refused read's error.
//
// Returns:
//   - error: cause wrapped in [ErrRepository] when the refused size was
//     already the smallest.
func (r *reader) shrink(refused int, cause error) error {
	if refused <= minChunk {
		return fmt.Errorf("%w: reads of %d bytes refused: %w", ErrRepository, refused, cause)
	}

	r.chunk = max(refused/shrinkFactor, minChunk)

	return nil
}
