// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package frame

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// Server is one server gpsu keeps and what runs its fans.
type Server struct {
	// Name is the server's name.
	Name string

	// Problem says why a stopped server did not start, or is "".
	Problem string

	// Kind is what runs a running server's fans, or "" for a stopped one.
	Kind live.Controller

	// Running reports a server whose fan control runs.
	Running bool
}

// urgency lists the tones of attention from none to the most urgent.
var urgency = []ui.Tone{ui.ToneNormal, ui.ToneWarn, ui.ToneCritical}

// Attention returns how urgently a server needs an admin to look at it. A
// stopped server is critical. So is one without readings or one whose fans
// run at their maximum. A failed fan command is critical too. The iDRAC
// running the fans after a handoff is a warning. Any other server needs no
// attention. Passive mode and an override are someone's choice, so they need
// none.
//
// Returns:
//   - ui.Tone: critical, warn, or normal for none.
func (s *Server) Attention() ui.Tone {
	switch {
	case !s.Running, s.Kind == live.ControllerUnreadable, s.Kind == live.ControllerFailed,
		s.Kind == live.ControllerMaximum:
		return ui.ToneCritical
	case s.Kind == live.ControllerIDRAC:
		return ui.ToneWarn
	default:
		return ui.ToneNormal
	}
}

// Servers lists every server in name order with what runs its fans. Without
// an inventory it lists the running servers.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []Server: the servers.
//   - error: a failed query.
func (f *Frame) Servers(ctx context.Context) ([]Server, error) {
	if f.deps.Inventory == nil {
		running := f.deps.Live.Servers()
		listed := make([]Server, 0, len(running))

		for _, server := range running {
			listed = append(listed, Server{
				Name: server.Name, Problem: "", Kind: f.Control(server.Name).Kind, Running: true,
			})
		}

		slices.SortFunc(listed, func(a, b Server) int { return strings.Compare(a.Name, b.Name) })

		return listed, nil
	}

	stored, err := f.deps.Inventory.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list servers: %w", err)
	}

	listed := make([]Server, 0, len(stored))

	for i := range stored {
		server := &stored[i]
		entry := Server{Name: server.Settings.Name, Problem: server.Problem, Kind: "", Running: server.Running}

		if server.Running {
			entry.Kind = f.Control(server.Settings.Name).Kind
		}

		listed = append(listed, entry)
	}

	return listed, nil
}

// Attention returns how urgently the fleet needs an admin to look at it. That
// is the most urgent of its servers. The tab's icon shows it.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - ui.Tone: critical, warn, or normal for none.
//   - error: a failed query.
func (f *Frame) Attention(ctx context.Context) (ui.Tone, error) {
	servers, err := f.Servers(ctx)
	if err != nil {
		return ui.ToneNormal, err
	}

	worst := ui.ToneNormal

	for i := range servers {
		if tone := servers[i].Attention(); slices.Index(urgency, tone) > slices.Index(urgency, worst) {
			worst = tone
		}
	}

	return worst, nil
}
