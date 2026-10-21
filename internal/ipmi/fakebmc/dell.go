// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fakebmc

import (
	"bytes"
	"slices"

	"github.com/nicholas-fedor/gpsu/internal/dell"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// FanState is the fake BMC's fan control state.
type FanState struct {
	// Speed is the last manual fan speed set, in percent.
	Speed uint8

	// Manual reports fan control taken from the iDRAC.
	Manual bool

	// PCIeCooling reports the default cooling response to third-party PCIe
	// cards as enabled.
	PCIeCooling bool
}

// Dell fan control request layouts, from the dell package's documentation.
const (
	// modeRequestLength is the subcommand and the mode.
	modeRequestLength = 2

	// speedRequestLength is the subcommand, the fan selector, and the speed.
	speedRequestLength = 3

	// pcieQueryLength is the operation and the five-byte parameter selector.
	pcieQueryLength = 6

	// pcieSetLength adds the five value bytes.
	pcieSetLength = 11

	// pcieValueOffset is the byte of a set request that holds the setting.
	pcieValueOffset = 8
)

// Dell OEM request and response bytes, from the dell package's documentation.
const (
	subcommandMode, subcommandSpeed = 0x01, 0x02
	modeManual, modeAuto            = 0x00, 0x01
	allFans                         = 0xFF
	pcieQuery, pcieSet              = 0x01, 0x00
	pcieEnabled, pcieDisabled       = 0x00, 0x01
)

// Bytes around the setting in the cooling response query's answer.
var (
	// pcieAnswer precedes the setting.
	pcieAnswer = []byte{0x16, 0x05, 0x00, 0x00, 0x00, 0x05, 0x00}

	// pcieAnswerTail follows the setting.
	pcieAnswerTail = []byte{0x00, 0x00}
)

// Fans returns the fan control state.
//
// Returns:
//   - FanState: the state.
func (s *Server) Fans() FanState {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.fans
}

// dell answers Dell's OEM fan and PCIe cooling commands, which need the
// Administrator privilege level.
//
// Parameters:
//   - req: an OEM request.
//   - privilege: the session's privilege level.
//
// Returns:
//   - ipmi.Response: the response.
func (s *Server) dell(req ipmi.Request, privilege ipmi.Privilege) ipmi.Response {
	switch {
	case s.cfg.RejectDellCommands:
		return fail(ipmi.CompletionInvalidCommand)
	case privilege < ipmi.PrivilegeAdministrator:
		return fail(ipmi.CompletionInsufficientPrivilege)
	case req.Command == dell.CmdFanControl:
		return s.fanControl(req.Data)
	case req.Command == dell.CmdPCIeCooling:
		return s.pcieCooling(req.Data)
	default:
		return fail(ipmi.CompletionInvalidCommand)
	}
}

// fanControl answers the fan mode and speed subcommands.
//
// Parameters:
//   - data: the request data.
//
// Returns:
//   - ipmi.Response: the response.
func (s *Server) fanControl(data []byte) ipmi.Response {
	switch {
	case bytes.Equal(data, []byte{subcommandMode, modeManual}):
		s.fans.Manual = true
	case bytes.Equal(data, []byte{subcommandMode, modeAuto}):
		s.fans.Manual = false
	case len(data) == speedRequestLength && data[0] == subcommandSpeed && data[1] == allFans &&
		data[2] <= dell.MaxPercent:
		s.fans.Speed = data[2]
	case len(data) == modeRequestLength || len(data) == speedRequestLength:
		return fail(ipmi.CompletionInvalidDataField)
	default:
		return fail(ipmi.CompletionRequestLengthInvalid)
	}

	return ok(nil)
}

// pcieCooling answers the third-party PCIe card cooling response query and
// set.
//
// Parameters:
//   - data: the request data.
//
// Returns:
//   - ipmi.Response: the response.
func (s *Server) pcieCooling(data []byte) ipmi.Response {
	query := dell.PCIeCoolingRequest(pcieQuery).Data

	switch {
	case len(data) == pcieQueryLength && bytes.Equal(data, query):
		state := byte(pcieDisabled)
		if s.fans.PCIeCooling {
			state = pcieEnabled
		}

		return ok(append(append(slices.Clone(pcieAnswer), state), pcieAnswerTail...))
	case len(data) == pcieSetLength && data[0] == pcieSet && bytes.Equal(data[1:pcieQueryLength], query[1:]):
		s.fans.PCIeCooling = data[pcieValueOffset] == pcieEnabled

		return ok(nil)
	default:
		return fail(ipmi.CompletionInvalidDataField)
	}
}
