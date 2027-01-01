// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/pflag"

	"github.com/nicholas-fedor/gpsu/internal/client/mode"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Mode holds the flags of one mode command.
type Mode struct {
	// set is the flag set the flags were bound to. It tells which flags the
	// user passed.
	set *pflag.FlagSet

	// For is the --for value.
	For time.Duration

	// All is the --all value.
	All bool
}

// Mode flag names.
const (
	// FlagFor is how long an override lasts.
	FlagFor = "for"

	// FlagAll hands every server to the iDRAC.
	FlagAll = "all"
)

// Limits of the mode command's arguments.
const (
	// maxPercent is the fastest fixed speed.
	maxPercent = 100

	// serverAndMode counts the arguments every server's change starts with.
	serverAndMode = 2
)

// extraArgs counts the arguments each mode takes after it.
var extraArgs = map[mode.Mode]int{mode.ModeFixed: 1, mode.ModeIDRAC: 0, mode.ModeCurve: 0}

// Errors of the mode command's arguments.
var (
	// errModeArgs reports arguments that ask for no mode.
	errModeArgs = errors.New("give a server and idrac, fixed with a percent, or curve")

	// errAllArgs reports --all with anything but idrac.
	errAllArgs = errors.New("--all only hands off every server's fans to the iDRAC, so give idrac alone")

	// errPercent reports a speed that is not a percent.
	errPercent = fmt.Errorf("a fixed speed is a percent from 0 to %d", maxPercent)

	// errForCurve reports --for with an end to an override.
	errForCurve = errors.New("--for does not apply to curve or --all")

	// errForPositive reports an override that would not last.
	errForPositive = errors.New("--for must be positive")
)

// Bind registers the mode flags on a flag set.
//
// Parameters:
//   - set: the command's flag set.
func (m *Mode) Bind(set *pflag.FlagSet) {
	m.set = set

	set.DurationVar(&m.For, FlagFor, 0,
		"how long the override lasts as a duration like 30m (default: the admin's default)")
	set.BoolVar(&m.All, FlagAll, false,
		"hand off every server's fans to the iDRAC for the admin's Hand off all duration")
}

// Resolve reads the command's arguments and flags as a change.
//
// Parameters:
//   - args: the server, the mode, and a percent for a fixed speed. With
//     --all, idrac alone.
//
// Returns:
//   - mode.Request: the change.
//   - error: [config.ErrInvalidSetting] for arguments that ask for no change.
func (m *Mode) Resolve(args []string) (mode.Request, error) {
	request, err := m.request(args)
	if err != nil {
		return mode.Request{}, fmt.Errorf("%w: %w", config.ErrInvalidSetting, err)
	}

	return request, nil
}

// request reads the arguments as a change.
//
// Parameters:
//   - args: the arguments.
//
// Returns:
//   - mode.Request: the change.
//   - error: why the arguments ask for no change.
func (m *Mode) request(args []string) (mode.Request, error) {
	passedFor := m.set != nil && m.set.Changed(FlagFor)

	switch {
	case m.All:
		return allRequest(args, passedFor)
	case passedFor && m.For <= 0:
		return mode.Request{}, errForPositive
	case len(args) < serverAndMode:
		return mode.Request{}, errModeArgs
	default:
		return serverRequest(args, m.For, passedFor)
	}
}

// allRequest reads the arguments of handing every server off.
//
// Parameters:
//   - args: idrac alone.
//   - passedFor: whether --for was passed.
//
// Returns:
//   - mode.Request: the change.
//   - error: why the arguments ask for no change.
func allRequest(args []string, passedFor bool) (mode.Request, error) {
	switch {
	case len(args) != 1 || mode.Mode(args[0]) != mode.ModeIDRAC:
		return mode.Request{}, errAllArgs
	case passedFor:
		return mode.Request{}, errForCurve
	default:
		return mode.Request{Server: "", Mode: mode.ModeIDRAC, Percent: 0, For: 0}, nil
	}
}

// serverRequest reads the arguments of one server's change.
//
// Parameters:
//   - args: the server, the mode, and a percent for a fixed speed.
//   - lasts: the --for value.
//   - passedFor: whether --for was passed.
//
// Returns:
//   - mode.Request: the change.
//   - error: why the arguments ask for no change.
func serverRequest(args []string, lasts time.Duration, passedFor bool) (mode.Request, error) {
	request := mode.Request{Server: args[0], Mode: mode.Mode(args[1]), Percent: 0, For: lasts}
	extra := args[serverAndMode:]

	wanted, known := extraArgs[request.Mode]

	switch {
	case !known || len(extra) != wanted:
		return mode.Request{}, errModeArgs
	case request.Mode == mode.ModeCurve && passedFor:
		return mode.Request{}, errForCurve
	case request.Mode != mode.ModeFixed:
		return request, nil
	default:
		percent, err := util.ParseNumber(extra[0])
		if err != nil || percent < 0 || percent > maxPercent {
			return mode.Request{}, errPercent
		}

		request.Percent = percent

		return request, nil
	}
}
