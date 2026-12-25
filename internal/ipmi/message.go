// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ipmi

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Request is an IPMI request message.
type Request struct {
	// Data is the request data. It excludes the command and checksums.
	Data []byte

	// NetFn is the request's network function.
	NetFn NetFn

	// Command is the command number within the network function.
	Command uint8
}

// Response is an IPMI response message.
type Response struct {
	// Data is the response data that follows the completion code.
	Data []byte

	// GUID is the GUID the BMC sent at the login that carried the request. It isn't part
	// of the message. It is zeros when the login failed.
	GUID GUID

	// Code is the completion code.
	Code CompletionCode
}

// Header identifies the request a response answers.
type Header struct {
	// NetFn is the message's network function.
	NetFn NetFn

	// Command is the command number.
	Command uint8

	// Sequence is the requester's sequence number, 0 to 63.
	Sequence uint8
}

// Addresses and field limits of the LAN message format. IPMI v2.0 rev 1.1
// §13.8, "IPMI LAN Message Format", and §5.5 for the software IDs.
const (
	// BMCAddress is the BMC's responder slave address.
	BMCAddress uint8 = 0x20

	// ConsoleAddress is the remote console software ID (81h) used as the
	// requester address.
	ConsoleAddress uint8 = 0x81

	// SequenceMask limits a requester sequence number to its 6 bits.
	SequenceMask uint8 = 0x3F

	// lunBits is how far a network function or sequence number is shifted to
	// leave room for its 2-bit LUN.
	lunBits = 2

	// requestOverhead is the address, network function, sequence, command,
	// and checksum bytes around request data.
	requestOverhead = 7

	// responseOverhead is requestOverhead plus the completion code.
	responseOverhead = 8
)

// Offsets of the fields shared by requests and responses. IPMI v2.0 rev 1.1
// §13.8.
const (
	// offsetTarget is the responder address of a request or the requester
	// address of a response.
	offsetTarget = 0

	// offsetNetFn holds the network function and the target's LUN.
	offsetNetFn = 1

	// offsetHeaderChecksum is the checksum over the first two bytes.
	offsetHeaderChecksum = 2

	// offsetSource is the requester address of a request or the responder
	// address of a response.
	offsetSource = 3

	// offsetSequence holds the sequence number and the source's LUN.
	offsetSequence = 4

	// offsetCommand is the command number.
	offsetCommand = 5

	// offsetBody is where request data starts. A response's completion code
	// starts there too.
	offsetBody = 6
)

// ErrMalformedMessage reports a message that does not follow the LAN message
// format.
var ErrMalformedMessage = errors.New("ipmi: malformed message")

// EncodeRequest returns the LAN message bytes for req.
//
// The layout is IPMI v2.0 rev 1.1 §13.8: responder address, network function
// and LUN, checksum, requester address, sequence and LUN, command, data, and
// a checksum over everything after the first checksum.
//
// Parameters:
//   - req: the request.
//   - sequence: the requester sequence number. Only its low 6 bits are used.
//
// Returns:
//   - []byte: the encoded message.
func EncodeRequest(req Request, sequence uint8) []byte {
	return encode(
		BMCAddress, req.NetFn, ConsoleAddress, sequence, req.Command, nil, req.Data,
	)
}

// EncodeResponse returns the LAN message bytes for a response to header.
//
// A BMC sends it. gpsu uses it in the fake BMC its tests talk to.
//
// Parameters:
//   - header: the request being answered. It holds the request network
//     function.
//   - resp: the completion code and response data.
//
// Returns:
//   - []byte: the encoded message.
func EncodeResponse(header Header, resp Response) []byte {
	return encode(
		ConsoleAddress, header.NetFn.Response(), BMCAddress, header.Sequence,
		header.Command, []byte{byte(resp.Code)}, resp.Data,
	)
}

// DecodeRequest parses a request message.
//
// A BMC receives it. gpsu uses it in the fake BMC its tests talk to.
//
// Parameters:
//   - message: the LAN message bytes.
//
// Returns:
//   - Header: the network function, command, and sequence number.
//   - Request: the request.
//   - error: [ErrMalformedMessage] for a short message, a wrong checksum, or a
//     response network function.
func DecodeRequest(message []byte) (Header, Request, error) {
	header, body, err := decode(message, requestOverhead)
	if err != nil {
		return Header{}, Request{}, err
	}

	if header.NetFn.IsResponse() {
		return Header{}, Request{}, fmt.Errorf("%w: response network function 0x%02X in a request",
			ErrMalformedMessage, uint8(header.NetFn))
	}

	return header, Request{Data: body, NetFn: header.NetFn, Command: header.Command}, nil
}

// DecodeResponse parses a response message.
//
// Parameters:
//   - message: the LAN message bytes.
//
// Returns:
//   - Header: the response's network function, command, and sequence number.
//   - Response: the completion code and data.
//   - error: [ErrMalformedMessage] for a short message, a wrong checksum, or a
//     request network function.
func DecodeResponse(message []byte) (Header, Response, error) {
	header, body, err := decode(message, responseOverhead)
	if err != nil {
		return Header{}, Response{}, err
	}

	if !header.NetFn.IsResponse() {
		return Header{}, Response{}, fmt.Errorf("%w: request network function 0x%02X in a response",
			ErrMalformedMessage, uint8(header.NetFn))
	}

	return header, Response{Data: body[1:], GUID: GUID{}, Code: CompletionCode(body[0])}, nil
}

// encode lays out one LAN message.
//
// Parameters:
//   - target: the first address byte.
//   - netFn: the network function.
//   - source: the second address byte.
//   - sequence: the requester sequence number.
//   - command: the command number.
//   - prefix: bytes before data such as a completion code.
//   - data: the message data.
//
// Returns:
//   - []byte: the encoded message.
func encode(target uint8, netFn NetFn, source, sequence, command uint8, prefix, data []byte) []byte {
	netFnLUN := byte(netFn) << lunBits
	headerChecksum := Checksum([]byte{target, netFnLUN})

	message := make([]byte, 0, requestOverhead+len(prefix)+len(data))

	message = append(message, target, netFnLUN, headerChecksum, source, (sequence&SequenceMask)<<lunBits, command)
	message = append(message, prefix...)
	message = append(message, data...)

	return append(message, Checksum(message[offsetSource:]))
}

// decode validates a LAN message's length and checksums and splits it.
//
// Parameters:
//   - message: the LAN message bytes.
//   - overhead: the minimum length of the message kind.
//
// Returns:
//   - Header: the network function, command, and sequence number.
//   - []byte: the body after the command. It excludes the trailing checksum.
//   - error: [ErrMalformedMessage] for a short message or a wrong checksum.
func decode(message []byte, overhead int) (Header, []byte, error) {
	if len(message) < overhead {
		return Header{}, nil, fmt.Errorf("%w: %d bytes, want at least %d",
			ErrMalformedMessage, len(message), overhead)
	}

	if Checksum(message[offsetTarget:offsetHeaderChecksum]) != message[offsetHeaderChecksum] {
		return Header{}, nil, fmt.Errorf("%w: header checksum mismatch", ErrMalformedMessage)
	}

	last := len(message) - 1
	if Checksum(message[offsetSource:last]) != message[last] {
		return Header{}, nil, fmt.Errorf("%w: data checksum mismatch", ErrMalformedMessage)
	}

	header := Header{
		NetFn:    NetFn(message[offsetNetFn] >> lunBits),
		Command:  message[offsetCommand],
		Sequence: message[offsetSequence] >> lunBits,
	}

	return header, append([]byte(nil), message[offsetBody:last]...), nil
}

// littleEndian24 reads a 3-byte little-endian number such as an IANA
// enterprise number.
//
// Parameters:
//   - data: at least 3 bytes with the least significant first.
//
// Returns:
//   - uint32: the number.
func littleEndian24(data []byte) uint32 {
	return binary.LittleEndian.Uint32([]byte{data[0], data[1], data[2], 0})
}

// Checksum returns the 2's complement checksum of data. The bytes plus the
// checksum sum to zero modulo 256. IPMI v2.0 rev 1.1 §13.8.
//
// Parameters:
//   - data: the bytes the checksum covers.
//
// Returns:
//   - uint8: the checksum byte.
func Checksum(data []byte) uint8 {
	var sum uint8

	for _, b := range data {
		sum += b
	}

	return -sum
}
