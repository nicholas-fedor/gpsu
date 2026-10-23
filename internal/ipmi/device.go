// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ipmi

import (
	"context"
	"encoding/binary"
	"fmt"
)

// DeviceID describes the BMC as Get Device ID returns it.
//
// See IPMI v2.0 rev 1.1 §20.1, "Get Device ID Command", Table 20-2.
type DeviceID struct {
	// AuxiliaryFirmware is the optional vendor-specific firmware detail. It is
	// empty when the BMC omits it.
	AuxiliaryFirmware []byte

	// ManufacturerID is the 20-bit IANA Private Enterprise number of the
	// manufacturer. Dell is [ManufacturerDell].
	ManufacturerID uint32

	// ProductID identifies the system within the manufacturer's numbering.
	ProductID uint16

	// DeviceID is the manufacturer's device number.
	DeviceID uint8

	// DeviceRevision is the binary-encoded device revision.
	DeviceRevision uint8

	// FirmwareMajor is the binary-encoded major firmware revision.
	FirmwareMajor uint8

	// FirmwareMinor is the BCD-encoded minor firmware revision.
	FirmwareMinor uint8

	// IPMIVersion is the BCD-encoded IPMI version. Its minor digit is in the
	// high nibble. 02h is IPMI v2.0.
	IPMIVersion uint8

	// AdditionalSupport is the bit field of logical device functions the BMC
	// supports.
	AdditionalSupport uint8

	// ProvidesDeviceSDRs reports whether the device provides Device SDRs.
	ProvidesDeviceSDRs bool

	// Updating reports that a firmware update, an SDR repository update, or
	// self-initialization is in progress.
	Updating bool
}

// ManufacturerDell is Dell's IANA Private Enterprise number.
const ManufacturerDell uint32 = 674

// CmdGetDeviceID is the Get Device ID command. IPMI v2.0 rev 1.1 §20.1,
// Table G-1.
const CmdGetDeviceID uint8 = 0x01

// Get Device ID response layout counted from the byte after the completion
// code. IPMI v2.0 rev 1.1 §20.1, Table 20-2.
const (
	// deviceIDLength is the length of the mandatory fields.
	deviceIDLength = 11

	// deviceIDAuxOffset is where the optional auxiliary firmware starts.
	deviceIDAuxOffset = 11

	// deviceSDRBit marks a device that provides Device SDRs.
	deviceSDRBit = 0x80

	// deviceRevisionMask keeps the device revision.
	deviceRevisionMask = 0x0F

	// deviceUpdatingBit marks an update or initialization in progress.
	deviceUpdatingBit = 0x80

	// firmwareMajorMask keeps the major firmware revision.
	firmwareMajorMask = 0x7F

	// manufacturerMask keeps the 20 bits of the manufacturer ID.
	manufacturerMask = 0x0FFFFF

	// nibbleBits is the width of one BCD digit.
	nibbleBits = 4

	// nibbleMask keeps one BCD digit.
	nibbleMask = 0x0F
)

// GetDeviceID asks the BMC to describe itself.
//
// Parameters:
//   - ctx: cancellation and deadline for the exchange.
//   - sender: the session that carries the request.
//
// Returns:
//   - DeviceID: the parsed response.
//   - error: a send or completion code error, or [ErrMalformedMessage] for a
//     short response.
func GetDeviceID(ctx context.Context, sender Sender) (DeviceID, error) {
	data, err := Do(ctx, sender, Request{Data: nil, NetFn: NetFnApp, Command: CmdGetDeviceID})
	if err != nil {
		return DeviceID{}, err
	}

	return ParseDeviceID(data)
}

// ParseDeviceID parses Get Device ID response data.
//
// Parameters:
//   - data: the response data after the completion code.
//
// Returns:
//   - DeviceID: the parsed fields.
//   - error: [ErrMalformedMessage] when data is shorter than the mandatory
//     fields.
func ParseDeviceID(data []byte) (DeviceID, error) {
	if len(data) < deviceIDLength {
		return DeviceID{}, fmt.Errorf("%w: Get Device ID response is %d bytes, want at least %d",
			ErrMalformedMessage, len(data), deviceIDLength)
	}

	return DeviceID{
		AuxiliaryFirmware:  append([]byte(nil), data[deviceIDAuxOffset:]...),
		ManufacturerID:     littleEndian24(data[6:9]) & manufacturerMask,
		ProductID:          binary.LittleEndian.Uint16(data[9:11]),
		DeviceID:           data[0],
		DeviceRevision:     data[1] & deviceRevisionMask,
		FirmwareMajor:      data[2] & firmwareMajorMask,
		FirmwareMinor:      data[3],
		IPMIVersion:        data[4],
		AdditionalSupport:  data[5],
		ProvidesDeviceSDRs: data[1]&deviceSDRBit != 0,
		Updating:           data[2]&deviceUpdatingBit != 0,
	}, nil
}

// FirmwareVersion formats the firmware revision the way Dell prints it. One
// example is "2.86" for major 2 and BCD minor 86h.
//
// Returns:
//   - string: the major and minor firmware revision.
func (d DeviceID) FirmwareVersion() string {
	return fmt.Sprintf("%d.%02x", d.FirmwareMajor, d.FirmwareMinor)
}

// IPMIVersionString formats the BCD IPMI version such as "2.0" for 02h.
//
// Returns:
//   - string: the major and minor IPMI version.
func (d DeviceID) IPMIVersionString() string {
	return fmt.Sprintf("%d.%d", d.IPMIVersion&nibbleMask, d.IPMIVersion>>nibbleBits)
}
