// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dell

import (
	"context"
	"errors"
	"fmt"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// Dell fan control command. It uses NetFn 30h and command 30h. NetFn 30h is
// the first OEM network function. A subcommand byte follows.
const (
	// CmdFanControl is the fan control command.
	CmdFanControl uint8 = 0x30

	// subcommandMode selects who controls the fans.
	subcommandMode uint8 = 0x01

	// subcommandSpeed sets the manual fan speed.
	subcommandSpeed uint8 = 0x02

	// modeManual gives fan control to the requester.
	modeManual uint8 = 0x00

	// modeAuto gives fan control back to the iDRAC's own thermal algorithm.
	modeAuto uint8 = 0x01

	// allFans addresses every fan at once.
	allFans uint8 = 0xFF

	// MaxPercent is the highest fan speed in percent of full speed.
	MaxPercent uint8 = 100
)

// ErrPercent reports a fan speed above [MaxPercent].
var ErrPercent = errors.New("dell: fan speed above 100 percent")

// Rejected reports whether the iDRAC rejected a fan command without carrying it
// out. It then doesn't know the command, or a security restriction blocks it.
// Those are completion codes C1h and D4h of IPMI v2.0 rev 1.1 §5.2, Table 5-2.
// Other codes leave open whether the command took effect.
//
// Parameters:
//   - err: the command's error, or nil.
//
// Returns:
//   - bool: true for one of the two codes.
func Rejected(err error) bool {
	failed, ok := errors.AsType[*ipmi.CompletionError](err)

	return ok && (failed.Code == ipmi.CompletionInvalidCommand || failed.Code == ipmi.CompletionInsufficientPrivilege)
}

// SetManual takes fan control from the iDRAC. The speed set by [SetSpeed]
// then holds. The request is NetFn 30h, command 30h, data 01h 00h.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: an administrator session.
//
// Returns:
//   - error: a send or completion code error.
func SetManual(ctx context.Context, sender ipmi.Sender) error {
	return fanControl(ctx, sender, "set manual fan control", subcommandMode, modeManual)
}

// SetAuto gives fan control back to the iDRAC's own thermal algorithm. The
// request is NetFn 30h, command 30h, data 01h 01h.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: an administrator session.
//
// Returns:
//   - error: a send or completion code error.
func SetAuto(ctx context.Context, sender ipmi.Sender) error {
	return fanControl(ctx, sender, "set automatic fan control", subcommandMode, modeAuto)
}

// SetSpeed sets every fan to a percentage of full speed. It takes effect while
// fan control is manual. The request is NetFn 30h, command 30h, data 02h FFh
// and the percentage. The percentage runs from 00h to 64h.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: an administrator session.
//   - percent: the fan speed from 0 to 100.
//
// Returns:
//   - error: [ErrPercent] above 100 percent, or a send or completion code
//     error.
func SetSpeed(ctx context.Context, sender ipmi.Sender, percent uint8) error {
	if percent > MaxPercent {
		return fmt.Errorf("%w: %d", ErrPercent, percent)
	}

	return fanControl(ctx, sender, "set fan speed", subcommandSpeed, allFans, percent)
}

// FanControlRequest returns the request for one fan control subcommand.
//
// Parameters:
//   - data: the subcommand and its arguments.
//
// Returns:
//   - ipmi.Request: the request.
func FanControlRequest(data ...byte) ipmi.Request {
	return ipmi.Request{Data: data, NetFn: ipmi.NetFnOEM, Command: CmdFanControl}
}

// fanControl sends one fan control subcommand.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: an administrator session.
//   - action: describes the subcommand in errors.
//   - data: the subcommand and its arguments.
//
// Returns:
//   - error: a send or completion code error.
func fanControl(ctx context.Context, sender ipmi.Sender, action string, data ...byte) error {
	_, err := ipmi.Do(ctx, sender, FanControlRequest(data...))
	if err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}

	return nil
}
