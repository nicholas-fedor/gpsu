// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dell

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// Dell third-party PCIe card cooling response command. It uses NetFn 30h,
// command CEh. With the default response enabled, the iDRAC raises fan speeds
// whenever it sees a PCIe card it does not recognize.
const (
	// CmdPCIeCooling is the command.
	CmdPCIeCooling uint8 = 0xCE

	// pcieQuery reads the setting.
	pcieQuery uint8 = 0x01

	// pcieSet writes the setting.
	pcieSet uint8 = 0x00

	// pcieStateOffset is the response byte that holds the setting: 00h enabled,
	// 01h disabled.
	pcieStateOffset = 7

	// pcieEnabled and pcieDisabled are the setting's values.
	pcieEnabled, pcieDisabled uint8 = 0x00, 0x01
)

// Fixed bytes of the cooling response requests.
var (
	// pcieParameter selects the cooling response setting.
	pcieParameter = []byte{0x16, 0x05, 0x00, 0x00, 0x00}

	// pcieValuePrefix and pcieValueSuffix surround the setting in a set
	// request.
	pcieValuePrefix, pcieValueSuffix = []byte{0x05, 0x00}, []byte{0x00, 0x00}
)

// ErrMalformedResponse reports a response that does not follow its layout.
var ErrMalformedResponse = errors.New("dell: malformed response")

// PCIeCooling reports whether the iDRAC's default cooling response to
// third-party PCIe cards is enabled. The request is NetFn 30h, command CEh,
// data 01h 16h 05h 00h 00h 00h.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session.
//
// Returns:
//   - bool: true when the default cooling response is enabled.
//   - error: a send or completion code error, or [ErrMalformedResponse].
func PCIeCooling(ctx context.Context, sender ipmi.Sender) (bool, error) {
	data, err := ipmi.Do(ctx, sender, PCIeCoolingRequest(pcieQuery))
	if err != nil {
		return false, fmt.Errorf("read PCIe cooling response: %w", err)
	}

	if len(data) <= pcieStateOffset {
		return false, fmt.Errorf("%w: % X", ErrMalformedResponse, data)
	}

	return data[pcieStateOffset] == pcieEnabled, nil
}

// DisablePCIeCooling turns off the iDRAC's default cooling response to
// third-party PCIe cards, so an unrecognized card no longer raises fan speeds.
// The request is NetFn 30h, command CEh, data 00h 16h 05h 00h 00h 00h 05h 00h
// 01h 00h 00h.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: an administrator session.
//
// Returns:
//   - error: a send or completion code error.
func DisablePCIeCooling(ctx context.Context, sender ipmi.Sender) error {
	return setPCIeCooling(ctx, sender, pcieDisabled)
}

// EnablePCIeCooling restores the iDRAC's default cooling response to
// third-party PCIe cards. The request is NetFn 30h, command CEh, data 00h 16h
// 05h 00h 00h 00h 05h 00h 00h 00h 00h.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: an administrator session.
//
// Returns:
//   - error: a send or completion code error.
func EnablePCIeCooling(ctx context.Context, sender ipmi.Sender) error {
	return setPCIeCooling(ctx, sender, pcieEnabled)
}

// PCIeCoolingRequest returns a cooling response request: the operation, the
// parameter selector, and any value bytes.
//
// Parameters:
//   - operation: 01h to query or 00h to set.
//   - value: the bytes after the parameter selector.
//
// Returns:
//   - ipmi.Request: the request.
func PCIeCoolingRequest(operation byte, value ...byte) ipmi.Request {
	data := append([]byte{operation}, pcieParameter...)

	return ipmi.Request{Data: append(data, value...), NetFn: ipmi.NetFnOEM, Command: CmdPCIeCooling}
}

// setPCIeCooling writes the cooling response setting.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: an administrator session.
//   - state: [pcieEnabled] or [pcieDisabled].
//
// Returns:
//   - error: a send or completion code error.
func setPCIeCooling(ctx context.Context, sender ipmi.Sender, state byte) error {
	value := append(append(slices.Clone(pcieValuePrefix), state), pcieValueSuffix...)

	_, err := ipmi.Do(ctx, sender, PCIeCoolingRequest(pcieSet, value...))
	if err != nil {
		return fmt.Errorf("set PCIe cooling response: %w", err)
	}

	return nil
}
