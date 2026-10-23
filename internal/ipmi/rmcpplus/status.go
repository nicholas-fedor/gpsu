// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rmcpplus

import (
	"errors"
	"fmt"
)

// StatusCode is the status byte of an Open Session Response or a RAKP
// message.
//
// See IPMI v2.0 rev 1.1 §13.24, Table 13-15.
type StatusCode uint8

// StatusError reports a session setup message whose status is not
// [StatusOK]. It matches [ErrStatus] with [errors.Is].
type StatusError struct {
	// Message names the setup message that carried the status.
	Message string

	// Code is the status the other side returned.
	Code StatusCode
}

// Status codes. IPMI v2.0 rev 1.1 §13.24, Table 13-15.
const (
	// StatusOK is "No errors".
	StatusOK StatusCode = 0x00

	// StatusInsufficientResources means no session could be created.
	StatusInsufficientResources StatusCode = 0x01

	// StatusInvalidSessionID means the session ID is not valid.
	StatusInvalidSessionID StatusCode = 0x02

	// StatusInvalidPayloadType means the payload type is not valid.
	StatusInvalidPayloadType StatusCode = 0x03

	// StatusInvalidAuthAlgorithm means the authentication algorithm is not
	// valid.
	StatusInvalidAuthAlgorithm StatusCode = 0x04

	// StatusInvalidIntegrityAlgorithm means the integrity algorithm is not
	// valid.
	StatusInvalidIntegrityAlgorithm StatusCode = 0x05

	// StatusNoMatchingAuthPayload means no authentication payload matched.
	StatusNoMatchingAuthPayload StatusCode = 0x06

	// StatusNoMatchingIntegrityPayload means no integrity payload matched.
	StatusNoMatchingIntegrityPayload StatusCode = 0x07

	// StatusInactiveSessionID means the session ID is not active.
	StatusInactiveSessionID StatusCode = 0x08

	// StatusInvalidRole means the requested role is not valid.
	StatusInvalidRole StatusCode = 0x09

	// StatusUnauthorizedRole means the role or privilege level is not
	// authorized.
	StatusUnauthorizedRole StatusCode = 0x0A

	// StatusInsufficientResourcesForRole means no session could be created at
	// the requested role.
	StatusInsufficientResourcesForRole StatusCode = 0x0B

	// StatusInvalidNameLength means the user name length is not valid.
	StatusInvalidNameLength StatusCode = 0x0C

	// StatusUnauthorizedName means the user name is not authorized.
	StatusUnauthorizedName StatusCode = 0x0D

	// StatusUnauthorizedGUID means the remote console rejected the BMC's
	// GUID.
	StatusUnauthorizedGUID StatusCode = 0x0E

	// StatusInvalidIntegrityCheck means an integrity check value or
	// authentication code did not match. A wrong password is one cause.
	StatusInvalidIntegrityCheck StatusCode = 0x0F

	// StatusInvalidConfidentialityAlgorithm means the confidentiality
	// algorithm is not valid.
	StatusInvalidConfidentialityAlgorithm StatusCode = 0x10

	// StatusNoCipherSuiteMatch means no cipher suite matched the proposed
	// algorithms.
	StatusNoCipherSuiteMatch StatusCode = 0x11

	// StatusIllegalParameter means a parameter is illegal or unrecognized.
	StatusIllegalParameter StatusCode = 0x12
)

// ErrStatus matches every [StatusError].
var ErrStatus = errors.New("rmcpplus: session setup rejected")

// statusNames holds the Table 13-15 description of each status code.
var statusNames = map[StatusCode]string{
	StatusOK:                              "no errors",
	StatusInsufficientResources:           "insufficient resources to create a session",
	StatusInvalidSessionID:                "invalid session ID",
	StatusInvalidPayloadType:              "invalid payload type",
	StatusInvalidAuthAlgorithm:            "invalid authentication algorithm",
	StatusInvalidIntegrityAlgorithm:       "invalid integrity algorithm",
	StatusNoMatchingAuthPayload:           "no matching authentication payload",
	StatusNoMatchingIntegrityPayload:      "no matching integrity payload",
	StatusInactiveSessionID:               "inactive session ID",
	StatusInvalidRole:                     "invalid role",
	StatusUnauthorizedRole:                "unauthorized role or privilege level requested",
	StatusInsufficientResourcesForRole:    "insufficient resources to create a session at the requested role",
	StatusInvalidNameLength:               "invalid name length",
	StatusUnauthorizedName:                "unauthorized name",
	StatusUnauthorizedGUID:                "unauthorized GUID",
	StatusInvalidIntegrityCheck:           "invalid integrity check value",
	StatusInvalidConfidentialityAlgorithm: "invalid confidentiality algorithm",
	StatusNoCipherSuiteMatch:              "no cipher suite match with proposed security algorithms",
	StatusIllegalParameter:                "illegal or unrecognized parameter",
}

// String describes the status code.
//
// Returns:
//   - string: the Table 13-15 description and the code in hex.
func (s StatusCode) String() string {
	if name, ok := statusNames[s]; ok {
		return fmt.Sprintf("%s (0x%02X)", name, uint8(s))
	}

	return fmt.Sprintf("reserved status (0x%02X)", uint8(s))
}

// Error describes the rejected setup message.
//
// Returns:
//   - string: the message name and its status.
func (e *StatusError) Error() string {
	return fmt.Sprintf("rmcpplus: %s: %s", e.Message, e.Code)
}

// Is reports whether target is [ErrStatus].
//
// Parameters:
//   - target: the error compared by [errors.Is].
//
// Returns:
//   - bool: true for [ErrStatus].
func (e *StatusError) Is(target error) bool {
	return target == ErrStatus
}
