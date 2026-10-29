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
	latest, ok := f.deps.Live.Latest(server)
	state := live.ControlOf(&latest, ok, f.deps.Overrides.Get(server))
	percent := strconv.FormatFloat(state.Percent, 'f', 0, 64) + "%"

	switch state.Controller {
	case live.ControllerUnreadable:
		return Control{
			Short: "no data", Label: "No readings", Detail: "The iDRAC runs the fans until readings return.",
			Kind: state.Controller, Tone: ui.ToneCritical,
		}
	case live.ControllerPassive:
		return Control{
			Short: "passive", Label: "Passive", Detail: "gpsu records fan speeds but doesn't change them.",
			Kind: state.Controller, Tone: ui.ToneWarn,
		}
	case live.ControllerOverride:
		ends := "Ends " + state.Expires.Format("15:04") + "."
		if state.Override == control.OverrideAuto {
			return Control{
				Short: "iDRAC", Label: "Override · iDRAC auto", Detail: ends, Kind: state.Controller, Tone: ui.ToneInfo,
			}
		}

		return Control{
			Short: percent + " ovr", Label: "Override · " + percent, Detail: ends, Kind: state.Controller,
			Tone: ui.ToneInfo,
		}
	case live.ControllerIDRAC:
		return Control{
			Short: "iDRAC", Label: "iDRAC auto", Detail: handoffDetail(state.Reason), Kind: state.Controller,
			Tone: ui.ToneWarn,
		}
	case live.ControllerCurve:
		return Control{
			Short: percent, Label: "Curve · " + percent, Detail: "", Kind: state.Controller, Tone: ui.ToneNormal,
		}
	case live.ControllerMaximum:
		return Control{
			Short: "max", Label: "Maximum · " + percent, Detail: hotDetail(state.Reason), Kind: state.Controller,
			Tone: ui.ToneCritical,
		}
	default:
		return Control{
			Short: "…", Label: "Waiting", Detail: "No readings yet.", Kind: state.Controller, Tone: ui.ToneNormal,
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
	return layout.NavServer{Name: server, Status: c.Short, Tone: c.Tone}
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
	if reason == "" {
		return "The iDRAC runs the fans."
	}

	return "Handed off because " + reasonText(reason) + "."
}

// reasonText names why the governor acted in words for the page.
//
// Parameters:
//   - reason: the governor's reason.
//
// Returns:
//   - string: the reason, such as "the inlet temperature passed its limit".
func reasonText(reason control.Reason) string {
	switch reason {
	case control.ReasonReadFailed:
		return "the sensors couldn't be read"
	case control.ReasonNoCPU:
		return "no CPU temperature was read"
	case control.ReasonNoInlet:
		return "no inlet temperature was read"
	case control.ReasonControlTemp:
		return "the control temperature passed its limit"
	case control.ReasonInlet:
		return "the inlet temperature passed its limit"
	case control.ReasonExhaust:
		return "the exhaust temperature passed its limit"
	case control.ReasonOverride:
		return "of an override"
	default:
		return strings.ReplaceAll(string(reason), "_", " ")
	}
}
