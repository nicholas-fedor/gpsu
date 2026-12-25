// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package frame

import (
	"strconv"
	"strings"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// Control says who controls a server's fans in three ways.
type Control struct {
	// Short is the sidebar's few characters.
	Short string

	// Label is the fan control widget's label.
	Label string

	// Detail says more.
	Detail string

	// Kind is what runs the fans, such as the curve or the iDRAC.
	Kind live.Controller

	// Tone is how it reads at a glance.
	Tone ui.Tone

	// Attention is how urgently an admin should look at the server. It is
	// critical, warn, or normal for none. Passive mode and an override are
	// someone's choice, so they need none.
	Attention ui.Tone
}

// Control says who controls a server's fans now. It uses the words of the
// sidebar and the fan control widget.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - Control: who controls its fans.
func (f *Frame) Control(server string) Control {
	listed, _ := f.deps.Live.Server(server)
	state := live.ControlOf(listed, f.deps.Live.Latest(server), f.deps.Overrides.Get(server))
	percent := strconv.FormatFloat(state.Percent, 'f', 0, 64) + "%"

	switch state.Controller {
	case live.ControllerUnreadable:
		return Control{
			Short: "no data", Label: "No readings", Detail: unreadDetail(&state), Kind: state.Controller,
			Tone: ui.ToneCritical, Attention: ui.ToneCritical,
		}
	case live.ControllerFailed:
		return Control{
			Short: "failed", Label: "Command failed", Kind: state.Controller, Tone: ui.ToneCritical,
			Attention: ui.ToneCritical, Detail: failedDetail("The last fan command failed.", &state),
		}
	case live.ControllerHandoffDue:
		return Control{
			Short: "failed", Label: "Handoff failed", Kind: state.Controller, Tone: ui.ToneCritical,
			Attention: ui.ToneCritical,
			Detail: "The iDRAC hasn't taken the fans back. They may still run at the last speed gpsu set. " +
				"gpsu keeps trying.",
		}
	case live.ControllerPassive:
		return Control{
			Short: "passive", Label: "Passive", Detail: "gpsu records fan speeds but doesn't change them.",
			Kind: state.Controller, Tone: ui.ToneWarn, Attention: ui.ToneNormal,
		}
	case live.ControllerOverride:
		return overridden(&state, percent)
	case live.ControllerIDRAC:
		return handedOff(state.Reason)
	case live.ControllerCurve:
		return Control{
			Short: percent, Label: "Curve · " + percent, Detail: "", Kind: state.Controller,
			Tone: ui.ToneNormal, Attention: ui.ToneNormal,
		}
	case live.ControllerMaximum:
		return Control{
			Short: "max", Label: "Maximum · " + percent, Detail: hotDetail(state.Reason), Kind: state.Controller,
			Tone: ui.ToneCritical, Attention: ui.ToneCritical,
		}
	default:
		return Control{
			Short: "…", Label: "Waiting", Detail: "No readings yet.", Kind: state.Controller,
			Tone: ui.ToneNormal, Attention: ui.ToneNormal,
		}
	}
}

// Nav returns a server's sidebar entry.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - layout.NavServer: the entry.
func (c Control) Nav(server string) layout.NavServer {
	return layout.NavServer{Name: server, Status: c.Short, Attention: c.Attention}
}

// View returns who controls a server's fans as the pages draw it.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - ui.ControlView: the view.
func (c Control) View(server string) ui.ControlView {
	return ui.ControlView{Server: server, Label: c.Label, Detail: c.Detail, Tone: c.Tone}
}

// unreadDetail says what runs the fans while the sensors can't be read.
//
// Parameters:
//   - state: who controls the fans.
//
// Returns:
//   - string: the explanation.
func unreadDetail(state *live.Control) string {
	if !state.Unsettled {
		return "The iDRAC runs the fans until readings return."
	}

	return failedDetail("gpsu couldn't hand off to the iDRAC.", state)
}

// failedDetail says what failed and what the fans were last set to.
//
// Parameters:
//   - problem: the sentence that says what failed.
//   - state: who controls the fans.
//
// Returns:
//   - string: the explanation.
func failedDetail(problem string, state *live.Control) string {
	return strings.TrimSpace(problem + " " + state.Mode.LastSet(uint8(state.Percent)))
}

// hotDetail says why the fans run at their maximum.
//
// Parameters:
//   - reason: the governor's reason.
//
// Returns:
//   - string: the explanation.
func hotDetail(reason control.Reason) string {
	return "Full speed because " + reasonText(reason) + "."
}

// handoffDetail says why the iDRAC runs the fans.
//
// Parameters:
//   - reason: the governor's reason.
//
// Returns:
//   - string: the explanation.
func handoffDetail(reason control.Reason) string {
	switch reason {
	case "":
		return "The iDRAC runs the fans."
	case control.ReasonTooWarm:
		return "gpsu takes the fans back once the control temperature falls further below its limit."
	default:
		return "Handed off because " + reasonText(reason) + "."
	}
}

// handedOff says that the iDRAC controls a server's fans after a handoff. The
// iDRAC can keep them for a while after an override to iDRAC auto. That is
// someone's choice, so it needs no attention. Any other handoff is a warning.
//
// Parameters:
//   - reason: the governor's reason.
//
// Returns:
//   - Control: the iDRAC's control.
func handedOff(reason control.Reason) Control {
	handoff := Control{
		Short: "iDRAC", Label: "iDRAC auto", Detail: handoffDetail(reason), Kind: live.ControllerIDRAC,
		Tone: ui.ToneWarn, Attention: ui.ToneWarn,
	}

	if reason == control.ReasonOverride {
		handoff.Tone, handoff.Attention = ui.ToneInfo, ui.ToneNormal
	}

	return handoff
}

// overridden says that someone's override controls a server's fans. That is
// their choice, so it needs no attention.
//
// Parameters:
//   - state: who controls the fans.
//   - percent: the override's fan speed.
//
// Returns:
//   - Control: the override's control.
func overridden(state *live.Control, percent string) Control {
	override := Control{
		Short: percent + " ovr", Label: "Override · " + percent, Detail: "Ends " + state.Expires.Format("15:04") + ".",
		Kind: live.ControllerOverride, Tone: ui.ToneInfo, Attention: ui.ToneNormal,
	}

	if state.Override == control.OverrideAuto {
		override.Short, override.Label = "iDRAC", "Override · iDRAC auto"
	}

	return override
}

// reasonText names why the governor acted in words for the page.
//
// Parameters:
//   - reason: the governor's reason.
//
// Returns:
//   - string: the reason, such as "the inlet temperature passed its limit".
func reasonText(reason control.Reason) string {
	switch {
	case reason.Hot():
		return "the " + reason.Temperature() + " passed its limit"
	case reason.Temperature() != "":
		return "no " + reason.Temperature() + " was read"
	case reason == control.ReasonReadFailed:
		return "the sensors couldn't be read"
	case reason == control.ReasonOverride:
		return "of an override"
	default:
		return strings.ReplaceAll(string(reason), "_", " ")
	}
}
