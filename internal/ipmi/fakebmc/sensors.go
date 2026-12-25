// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fakebmc

import (
	"encoding/binary"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
)

// command identifies a request the fake BMC answers itself.
type command struct {
	// netFn is the request's network function.
	netFn ipmi.NetFn

	// command is the command number.
	command uint8
}

// Get SDR request layout. IPMI v2.0 rev 1.1 §33.12, Table 33-6.
const (
	// getSDRLength is the request data length.
	getSDRLength = 6

	// readEntireRecord asks for the whole record.
	readEntireRecord = 0xFF

	// lastRecordID marks the end of the repository.
	lastRecordID = 0xFFFF
)

// Get Sensor Reading status bits. IPMI v2.0 rev 1.1 §35.14, Table 35-15.
const (
	// statusScanning marks a scanned sensor with events enabled.
	statusScanning = 0xC0

	// statusUnavailable marks an unavailable reading.
	statusUnavailable = 0x20
)

// Blip makes a sensor's next reads come back unavailable. Later reads return
// the sensor's reading again. A real iDRAC briefly reports its CPU sensors
// this way.
//
// Parameters:
//   - number: the sensor number.
//   - reads: how many reads come back unavailable.
func (s *Server) Blip(number uint8, reads int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.blips[number] = reads
}

// SetReading changes a sensor's raw reading.
//
// Parameters:
//   - number: the sensor number.
//   - raw: the new raw reading.
//   - unavailable: whether the reading is unavailable.
func (s *Server) SetReading(number, raw uint8, unavailable bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.cfg.Sensors {
		if s.cfg.Sensors[i].Record.Number == number {
			s.cfg.Sensors[i].Raw = raw
			s.cfg.Sensors[i].Unavailable = unavailable
		}
	}
}

// builtin answers the SDR, sensor, and DCMI requests the fake BMC serves
// itself.
//
// Parameters:
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response.
//   - bool: false when the request is for the handler.
func (s *Server) builtin(req ipmi.Request) (ipmi.Response, bool) {
	handlers := map[command]func([]byte) ipmi.Response{
		{netFn: ipmi.NetFnStorage, command: sdr.CmdReserveRepository}:    s.reserve,
		{netFn: ipmi.NetFnStorage, command: sdr.CmdGetSDR}:               s.getSDR,
		{netFn: ipmi.NetFnSensorEvent, command: sdr.CmdGetSensorReading}: s.sensorReading,
	}

	if s.cfg.Power != nil {
		powerReading := command{netFn: ipmi.NetFnGroupExtension, command: dcmi.CmdGetPowerReading}

		handlers[powerReading] = func([]byte) ipmi.Response { return ok(dcmi.MarshalPowerReading(*s.cfg.Power)) }
	}

	handle, found := handlers[command{netFn: req.NetFn, command: req.Command}]
	if !found {
		return ipmi.Response{}, false
	}

	return handle(req.Data), true
}

// getSDR answers Get SDR from the repository built from the sensors and
// records. IPMI v2.0 rev 1.1 §33.12.
//
// Parameters:
//   - data: the request data.
//
// Returns:
//   - ipmi.Response: the next record ID and the requested bytes.
func (s *Server) getSDR(data []byte) ipmi.Response {
	if len(data) != getSDRLength {
		return fail(ipmi.CompletionRequestLengthInvalid)
	}

	reservation := binary.LittleEndian.Uint16(data[0:])
	id, offset, count := binary.LittleEndian.Uint16(data[2:]), int(data[4]), int(data[5])

	records := s.repository()

	index := max(int(id), 1)
	if index > len(records) {
		return fail(ipmi.CompletionNotPresent)
	}

	if offset != 0 {
		code := s.checkReservation(reservation)
		if code != ipmi.CompletionOK {
			return fail(code)
		}
	}

	return s.slice(records, index, offset, count)
}

// checkReservation validates the reservation of a partial read. It cancels the
// reservation while [Config.ReservationCancels] asks for more cancellations.
//
// Parameters:
//   - reservation: the request's reservation ID.
//
// Returns:
//   - ipmi.CompletionCode: [ipmi.CompletionOK], or a reservation error.
func (s *Server) checkReservation(reservation uint16) ipmi.CompletionCode {
	if reservation != s.reservation {
		return ipmi.CompletionReservationInvalid
	}

	if s.cfg.ReservationCancels > 0 {
		s.cfg.ReservationCancels--

		s.reservation++

		return ipmi.CompletionReservationInvalid
	}

	return ipmi.CompletionOK
}

// slice returns a byte range of one record. It honors [Config.MaxSDRRead].
//
// Parameters:
//   - records: the repository.
//   - index: the 1-based record number.
//   - offset: the offset into the record.
//   - count: the number of bytes, or FFh for the rest of the record.
//
// Returns:
//   - ipmi.Response: the next record ID and the bytes.
func (s *Server) slice(records [][]byte, index, offset, count int) ipmi.Response {
	record := records[index-1]
	if count == readEntireRecord {
		count = len(record) - offset
	}

	if s.cfg.MaxSDRRead > 0 && count > s.cfg.MaxSDRRead {
		return fail(ipmi.CompletionCannotReturnBytes)
	}

	if offset+count > len(record) {
		return fail(ipmi.CompletionParameterOutOfRange)
	}

	next := uint16(index + 1) //nolint:gosec // The repository holds few records.
	if index == len(records) {
		next = lastRecordID
	}

	return ok(append(binary.LittleEndian.AppendUint16(nil, next), record[offset:offset+count]...))
}

// reserve answers Reserve SDR Repository with a new reservation. It cancels
// the last one. IPMI v2.0 rev 1.1 §33.11.
//
// Parameters:
//   - data: unused request data.
//
// Returns:
//   - ipmi.Response: the reservation ID.
func (s *Server) reserve(_ []byte) ipmi.Response {
	s.reservation++

	return ok(binary.LittleEndian.AppendUint16(nil, s.reservation))
}

// repository returns every record with record IDs numbered from 1.
//
// Returns:
//   - [][]byte: the records.
func (s *Server) repository() [][]byte {
	records := make([][]byte, 0, len(s.cfg.Sensors)+len(s.cfg.Records))

	for i, sensor := range s.cfg.Sensors {
		sensor.Record.RecordID = uint16(i + 1)

		records = append(records, sensor.Record.Marshal())
	}

	for _, record := range s.cfg.Records {
		numbered := append([]byte(nil), record...)
		binary.LittleEndian.PutUint16(numbered, uint16(len(records)+1)) //nolint:gosec // Few records.

		records = append(records, numbered)
	}

	return records
}

// sensorReading answers Get Sensor Reading. IPMI v2.0 rev 1.1 §35.14.
//
// Parameters:
//   - data: the request data that holds the sensor number.
//
// Returns:
//   - ipmi.Response: the reading, status, and threshold status.
func (s *Server) sensorReading(data []byte) ipmi.Response {
	if len(data) != 1 {
		return fail(ipmi.CompletionRequestLengthInvalid)
	}

	for _, sensor := range s.cfg.Sensors {
		if sensor.Record.Number != data[0] {
			continue
		}

		status := byte(statusScanning)
		if sensor.Unavailable || s.blips[sensor.Record.Number] > 0 {
			status |= statusUnavailable
		}

		if s.blips[sensor.Record.Number] > 0 {
			s.blips[sensor.Record.Number]--
		}

		return ok([]byte{sensor.Raw, status, 0x00})
	}

	return fail(ipmi.CompletionNotPresent)
}

// ok returns a successful response.
//
// Parameters:
//   - data: the response data.
//
// Returns:
//   - ipmi.Response: the response.
func ok(data []byte) ipmi.Response {
	return ipmi.Response{Data: data, GUID: ipmi.GUID{}, Code: ipmi.CompletionOK}
}

// fail returns a failed response.
//
// Parameters:
//   - code: the completion code.
//
// Returns:
//   - ipmi.Response: the response.
func fail(code ipmi.CompletionCode) ipmi.Response {
	return ipmi.Response{Data: nil, GUID: ipmi.GUID{}, Code: code}
}
