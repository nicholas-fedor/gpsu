// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ipmi

import (
	"errors"
	"fmt"
)

// CompletionCode is the status byte that opens every IPMI response.
//
// See IPMI v2.0 rev 1.1 §5.2, "Completion Codes", Table 5-2.
type CompletionCode uint8

// CompletionError reports a response whose completion code is not
// [CompletionOK]. It matches [ErrCompletionCode] with [errors.Is].
type CompletionError struct {
	// NetFn is the request's network function.
	NetFn NetFn

	// Command is the request's command number.
	Command uint8

	// Code is the completion code the BMC returned.
	Code CompletionCode
}

// Generic completion codes. IPMI v2.0 rev 1.1 §5.2, Table 5-2.
const (
	// CompletionOK is "Command Completed Normally".
	CompletionOK CompletionCode = 0x00

	// CompletionNodeBusy means command processing resources are temporarily
	// unavailable.
	CompletionNodeBusy CompletionCode = 0xC0

	// CompletionInvalidCommand means the command is unrecognized or
	// unsupported.
	CompletionInvalidCommand CompletionCode = 0xC1

	// CompletionInvalidCommandForLUN means the command is invalid for the
	// given LUN.
	CompletionInvalidCommandForLUN CompletionCode = 0xC2

	// CompletionTimeout means the command timed out while processing.
	CompletionTimeout CompletionCode = 0xC3

	// CompletionOutOfSpace means the command lacked storage space.
	CompletionOutOfSpace CompletionCode = 0xC4

	// CompletionReservationInvalid means the reservation was canceled or its
	// ID is invalid.
	CompletionReservationInvalid CompletionCode = 0xC5

	// CompletionRequestTruncated means the request data was truncated.
	CompletionRequestTruncated CompletionCode = 0xC6

	// CompletionRequestLengthInvalid means the request data length is invalid.
	CompletionRequestLengthInvalid CompletionCode = 0xC7

	// CompletionRequestLengthExceeded means a request data field exceeded its
	// length limit.
	CompletionRequestLengthExceeded CompletionCode = 0xC8

	// CompletionParameterOutOfRange means a request parameter is out of range.
	CompletionParameterOutOfRange CompletionCode = 0xC9

	// CompletionCannotReturnBytes means the requested number of data bytes
	// cannot be returned. SDR reads use it to ask for smaller chunks.
	CompletionCannotReturnBytes CompletionCode = 0xCA

	// CompletionNotPresent means the sensor, data, or record is not present.
	CompletionNotPresent CompletionCode = 0xCB

	// CompletionInvalidDataField means a request data field is invalid.
	CompletionInvalidDataField CompletionCode = 0xCC

	// CompletionIllegalForSensor means the command is illegal for the sensor
	// or record type.
	CompletionIllegalForSensor CompletionCode = 0xCD

	// CompletionResponseUnavailable means the response could not be provided.
	CompletionResponseUnavailable CompletionCode = 0xCE

	// CompletionDuplicateRequest means a duplicated request cannot be executed.
	CompletionDuplicateRequest CompletionCode = 0xCF

	// CompletionSDRUpdateMode means the SDR repository is in update mode.
	CompletionSDRUpdateMode CompletionCode = 0xD0

	// CompletionFirmwareUpdateMode means the device is in firmware update mode.
	CompletionFirmwareUpdateMode CompletionCode = 0xD1

	// CompletionInitializing means BMC initialization is in progress.
	CompletionInitializing CompletionCode = 0xD2

	// CompletionDestinationUnavailable means the request cannot be delivered.
	CompletionDestinationUnavailable CompletionCode = 0xD3

	// CompletionInsufficientPrivilege means the session's privilege level is
	// too low, or a security restriction applies.
	CompletionInsufficientPrivilege CompletionCode = 0xD4

	// CompletionNotSupportedInState means the command is not supported in the
	// present state.
	CompletionNotSupportedInState CompletionCode = 0xD5

	// CompletionSubFunctionDisabled means the command's sub-function is
	// disabled or unavailable.
	CompletionSubFunctionDisabled CompletionCode = 0xD6

	// CompletionUnspecified is "Unspecified error".
	CompletionUnspecified CompletionCode = 0xFF
)

// Completion code ranges. IPMI v2.0 rev 1.1 §5.2, Table 5-2.
const (
	// oemFirst and oemLast bound the device-specific (OEM) codes.
	oemFirst, oemLast uint8 = 0x01, 0x7E

	// commandFirst and commandLast bound the command-specific codes.
	commandFirst, commandLast uint8 = 0x80, 0xBE
)

// ErrCompletionCode matches every [CompletionError].
var ErrCompletionCode = errors.New("ipmi: command failed")

// completionNames holds the Table 5-2 description of each generic code.
var completionNames = map[CompletionCode]string{
	CompletionOK:                     "command completed normally",
	CompletionNodeBusy:               "node busy",
	CompletionInvalidCommand:         "invalid command",
	CompletionInvalidCommandForLUN:   "command invalid for given LUN",
	CompletionTimeout:                "timeout while processing command",
	CompletionOutOfSpace:             "out of space",
	CompletionReservationInvalid:     "reservation canceled or invalid reservation ID",
	CompletionRequestTruncated:       "request data truncated",
	CompletionRequestLengthInvalid:   "request data length invalid",
	CompletionRequestLengthExceeded:  "request data field length limit exceeded",
	CompletionParameterOutOfRange:    "parameter out of range",
	CompletionCannotReturnBytes:      "cannot return number of requested data bytes",
	CompletionNotPresent:             "requested sensor, data, or record not present",
	CompletionInvalidDataField:       "invalid data field in request",
	CompletionIllegalForSensor:       "command illegal for specified sensor or record type",
	CompletionResponseUnavailable:    "command response could not be provided",
	CompletionDuplicateRequest:       "cannot execute duplicated request",
	CompletionSDRUpdateMode:          "SDR repository in update mode",
	CompletionFirmwareUpdateMode:     "device in firmware update mode",
	CompletionInitializing:           "BMC initialization in progress",
	CompletionDestinationUnavailable: "destination unavailable",
	CompletionInsufficientPrivilege:  "insufficient privilege level",
	CompletionNotSupportedInState:    "command not supported in present state",
	CompletionSubFunctionDisabled:    "command sub-function disabled or unavailable",
	CompletionUnspecified:            "unspecified error",
}

// String describes the completion code.
//
// Returns:
//   - string: the Table 5-2 description and the code in hex.
func (c CompletionCode) String() string {
	if name, ok := completionNames[c]; ok {
		return fmt.Sprintf("%s (0x%02X)", name, uint8(c))
	}

	switch value := uint8(c); {
	case value >= oemFirst && value <= oemLast:
		return fmt.Sprintf("device-specific error (0x%02X)", uint8(c))
	case value >= commandFirst && value <= commandLast:
		return fmt.Sprintf("command-specific error (0x%02X)", uint8(c))
	default:
		return fmt.Sprintf("reserved completion code (0x%02X)", uint8(c))
	}
}

// Error describes the failed command and its completion code.
//
// Returns:
//   - string: the network function, command, and completion code.
func (e *CompletionError) Error() string {
	return fmt.Sprintf(
		"ipmi: netfn 0x%02X command 0x%02X: %s",
		uint8(e.NetFn), e.Command, e.Code,
	)
}

// Is reports whether target is [ErrCompletionCode].
//
// Parameters:
//   - target: the error compared by [errors.Is].
//
// Returns:
//   - bool: true for [ErrCompletionCode].
func (e *CompletionError) Is(target error) bool {
	return target == ErrCompletionCode
}
