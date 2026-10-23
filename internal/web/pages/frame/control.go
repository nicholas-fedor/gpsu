// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package frame

import (
	"strconv"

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
		return Control{Short: "no data", Label: "No readings", Detail: "The iDRAC has the fans.", Tone: ui.ToneCritical}
	case live.ControllerObserve:
		return Control{Short: "observe", Label: "Observe", Detail: "gpsu only watches.", Tone: ui.ToneWarn}
	case live.ControllerOverride:
		ends := "Ends " + state.Expires.Format("15:04") + "."
		if state.Override == control.OverrideAuto {
			return Control{Short: "iDRAC", Label: "Override · iDRAC", Detail: ends, Tone: ui.ToneInfo}
		}

		return Control{Short: percent + " ovr", Label: "Override · " + percent, Detail: ends, Tone: ui.ToneInfo}
	case live.ControllerIDRAC:
		return Control{Short: "iDRAC", Label: "iDRAC", Detail: handoffDetail(state.Reason), Tone: ui.ToneWarn}
	case live.ControllerCurve:
		return Control{Short: percent, Label: "Curve · " + percent, Detail: "", Tone: ui.ToneNormal}
	case live.ControllerMaximum:
		return Control{
			Short: "max", Label: "Maximum · " + percent, Detail: hotDetail(state.Reason), Tone: ui.ToneCritical,
		}
	default:
		return Control{Short: "…", Label: "Waiting", Detail: "No readings yet.", Tone: ui.ToneNormal}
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
	return "At its limit: " + string(reason) + "."
}

// handoffDetail says why the iDRAC has the fans.
//
// Parameters:
//   - reason: the governor's reason.
//
// Returns:
//   - string: the explanation.
func handoffDetail(reason control.Reason) string {
	if reason == "" {
		return "The iDRAC controls the fans."
	}

	return "Handed off: " + string(reason) + "."
}
