// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rmcpplus

import (
	"encoding/binary"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// OpenSessionRequest is the RMCP+ Open Session Request payload.
//
// See IPMI v2.0 rev 1.1 §13.17, Table 13-9. gpsu proposes exactly one
// algorithm of each kind. It never proposes the wildcard.
type OpenSessionRequest struct {
	// Algorithms are the proposed algorithms.
	Algorithms Algorithms

	// ConsoleSessionID is the remote console session ID.
	ConsoleSessionID uint32

	// Tag matches the response to the request.
	Tag uint8

	// MaxPrivilege is the requested maximum privilege level, or
	// [ipmi.PrivilegeHighest].
	MaxPrivilege ipmi.Privilege
}

// OpenSessionResponse is the RMCP+ Open Session Response payload.
//
// See IPMI v2.0 rev 1.1 §13.18, Table 13-10. When Status is not [StatusOK]
// only Tag, Status, MaxPrivilege, and ConsoleSessionID are present.
type OpenSessionResponse struct {
	// Algorithms are the algorithms the BMC selected.
	Algorithms Algorithms

	// ConsoleSessionID is the remote console session ID from the request.
	ConsoleSessionID uint32

	// BMCSessionID is the managed system session ID for the new session.
	BMCSessionID uint32

	// Tag is the request's tag.
	Tag uint8

	// Status is the RMCP+ status code.
	Status StatusCode

	// MaxPrivilege is the maximum privilege level allowed for the session.
	MaxPrivilege ipmi.Privilege
}

// Algorithm payload layout. Each payload is eight bytes. IPMI v2.0 rev 1.1
// §13.17, Table 13-9, bytes 9:32.
const (
	// proposalLength is the length of one algorithm payload. It is also the
	// value of its Payload Length field.
	proposalLength = 8

	// proposalLengthOffset is the Payload Length field.
	proposalLengthOffset = 3

	// proposalAlgorithmOffset is the algorithm number.
	proposalAlgorithmOffset = 4

	// proposalAlgorithmMask keeps the 6-bit algorithm number.
	proposalAlgorithmMask = 0x3F

	// proposalTypeAuth, proposalTypeIntegrity, and proposalTypeConfidentiality
	// are the Payload Type bytes of the three algorithm payloads.
	proposalTypeAuth, proposalTypeIntegrity, proposalTypeConfidentiality = 0x00, 0x01, 0x02
)

// Open Session message layout. IPMI v2.0 rev 1.1 Tables 13-9 and 13-10.
const (
	// openRequestLength is the length of an Open Session Request.
	openRequestLength = 32

	// openRequestProposals is where the request's algorithm payloads start.
	openRequestProposals = 8

	// openResponseLength is the length of a successful Open Session Response.
	openResponseLength = 36

	// openResponseErrorLength is the length of a failed Open Session Response.
	openResponseErrorLength = 8

	// openResponseProposals is where the response's algorithm payloads start.
	openResponseProposals = 12

	// sessionIDOffset is where the first session ID starts in both messages.
	sessionIDOffset = 4

	// secondSessionIDOffset is the managed system session ID in the response.
	secondSessionIDOffset = 8
)

// Marshal returns the payload bytes.
//
// Returns:
//   - []byte: the 32-byte Open Session Request.
func (r OpenSessionRequest) Marshal() []byte {
	var out [openRequestLength]byte

	out[0] = r.Tag
	out[1] = byte(r.MaxPrivilege.Level())
	binary.LittleEndian.PutUint32(out[sessionIDOffset:], r.ConsoleSessionID)
	putProposals(out[openRequestProposals:], r.Algorithms)

	return out[:]
}

// UnmarshalOpenSessionRequest parses an Open Session Request payload.
//
// Parameters:
//   - payload: the payload bytes.
//
// Returns:
//   - OpenSessionRequest: the parsed request.
//   - error: [ErrMalformedPacket] for a wrong length or a wildcard or
//     misordered algorithm payload.
func UnmarshalOpenSessionRequest(payload []byte) (OpenSessionRequest, error) {
	if len(payload) != openRequestLength {
		return OpenSessionRequest{}, fmt.Errorf("%w: %d-byte Open Session Request", ErrMalformedPacket, len(payload))
	}

	algorithms, err := parseProposals(payload[openRequestProposals:])
	if err != nil {
		return OpenSessionRequest{}, err
	}

	return OpenSessionRequest{
		Algorithms:       algorithms,
		ConsoleSessionID: binary.LittleEndian.Uint32(payload[sessionIDOffset:]),
		Tag:              payload[0],
		MaxPrivilege:     ipmi.Privilege(payload[1]).Level(),
	}, nil
}

// Marshal returns the payload bytes.
//
// Returns:
//   - []byte: the 36-byte response, or 8 bytes when Status is an error.
func (r OpenSessionResponse) Marshal() []byte {
	var out [openResponseLength]byte

	out[0], out[1], out[2] = r.Tag, byte(r.Status), byte(r.MaxPrivilege.Level())
	binary.LittleEndian.PutUint32(out[sessionIDOffset:], r.ConsoleSessionID)

	if r.Status != StatusOK {
		return out[:openResponseErrorLength]
	}

	binary.LittleEndian.PutUint32(out[secondSessionIDOffset:], r.BMCSessionID)
	putProposals(out[openResponseProposals:], r.Algorithms)

	return out[:]
}

// UnmarshalOpenSessionResponse parses an Open Session Response payload.
//
// Parameters:
//   - payload: the payload bytes.
//
// Returns:
//   - OpenSessionResponse: the parsed response. Its Status may be an error.
//   - error: [ErrMalformedPacket] for a wrong length or algorithm payload.
func UnmarshalOpenSessionResponse(payload []byte) (OpenSessionResponse, error) {
	if len(payload) < openResponseErrorLength {
		return OpenSessionResponse{}, fmt.Errorf("%w: %d-byte Open Session Response", ErrMalformedPacket, len(payload))
	}

	resp := OpenSessionResponse{
		Algorithms:       Algorithms{Auth: 0, Integrity: 0, Confidentiality: 0},
		ConsoleSessionID: binary.LittleEndian.Uint32(payload[sessionIDOffset:]),
		BMCSessionID:     0,
		Tag:              payload[0],
		Status:           StatusCode(payload[1]),
		MaxPrivilege:     ipmi.Privilege(payload[2]).Level(),
	}

	if resp.Status != StatusOK {
		return resp, nil
	}

	if len(payload) != openResponseLength {
		return OpenSessionResponse{}, fmt.Errorf("%w: %d-byte Open Session Response", ErrMalformedPacket, len(payload))
	}

	algorithms, err := parseProposals(payload[openResponseProposals:])
	if err != nil {
		return OpenSessionResponse{}, err
	}

	resp.BMCSessionID = binary.LittleEndian.Uint32(payload[secondSessionIDOffset:])
	resp.Algorithms = algorithms

	return resp, nil
}

// putProposals writes the three algorithm payloads.
//
// Parameters:
//   - out: 24 bytes to fill.
//   - algorithms: the algorithms to write.
func putProposals(out []byte, algorithms Algorithms) {
	for i, proposal := range [...][2]byte{
		{proposalTypeAuth, byte(algorithms.Auth)},
		{proposalTypeIntegrity, byte(algorithms.Integrity)},
		{proposalTypeConfidentiality, byte(algorithms.Confidentiality)},
	} {
		field := out[i*proposalLength:]

		field[0] = proposal[0]
		field[proposalLengthOffset] = proposalLength
		field[proposalAlgorithmOffset] = proposal[1] & proposalAlgorithmMask
	}
}

// parseProposals reads the three algorithm payloads.
//
// Parameters:
//   - data: 24 bytes of algorithm payloads.
//
// Returns:
//   - Algorithms: the three algorithms.
//   - error: [ErrMalformedPacket] for a wrong type, a wildcard, or a wrong
//     length.
func parseProposals(data []byte) (Algorithms, error) {
	var values [3]byte

	for i, wantType := range [...]byte{proposalTypeAuth, proposalTypeIntegrity, proposalTypeConfidentiality} {
		field := data[i*proposalLength : (i+1)*proposalLength]
		if field[0] != wantType || field[proposalLengthOffset] != proposalLength {
			return Algorithms{}, fmt.Errorf("%w: algorithm payload % X", ErrMalformedPacket, field)
		}

		values[i] = field[proposalAlgorithmOffset] & proposalAlgorithmMask
	}

	return Algorithms{
		Auth:            AuthAlgorithm(values[0]),
		Integrity:       IntegrityAlgorithm(values[1]),
		Confidentiality: ConfidentialityAlgorithm(values[2]),
	}, nil
}
