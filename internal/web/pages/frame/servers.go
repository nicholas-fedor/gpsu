// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package frame

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// Server is one server gpsu keeps and what runs its fans.
type Server struct {
	// Name is the server's name.
	Name string

	// Control says who controls the server's fans. A stopped server's says why
	// it stopped and has no kind.
	Control Control

	// Running reports a server whose fan control runs.
	Running bool
}

// urgency lists the tones of attention from none to the most urgent.
var urgency = []ui.Tone{ui.ToneNormal, ui.ToneWarn, ui.ToneCritical}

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
			listed = append(listed, Server{Name: server.Name, Control: f.Control(server.Name), Running: true})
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
		entry := Server{
			Name: server.Settings.Name, Running: server.Running,
			Control: Control{
				Short: "", Label: "Stopped", Detail: server.Problem, Kind: "",
				Tone: ui.ToneCritical, Attention: ui.ToneCritical,
			},
		}

		if server.Running {
			entry.Control = f.Control(server.Settings.Name)
		}

		listed = append(listed, entry)
	}

	return listed, nil
}

// Attention returns how urgently the fleet needs an admin to look at it. That
// is the most urgent of its servers. The tab's icon shows it.
//
// Parameters:
//   - servers: every server.
//
// Returns:
//   - ui.Tone: critical, warn, or normal for none.
func Attention(servers []Server) ui.Tone {
	worst := ui.ToneNormal

	for i := range servers {
		if tone := servers[i].Control.Attention; slices.Index(urgency, tone) > slices.Index(urgency, worst) {
			worst = tone
		}
	}

	return worst
}

// Sidebar returns the servers the sidebar lists. They are the ones whose fan
// control runs.
//
// Parameters:
//   - servers: every server.
//
// Returns:
//   - []layout.NavServer: the sidebar's servers in the same order.
func Sidebar(servers []Server) []layout.NavServer {
	listed := make([]layout.NavServer, 0, len(servers))

	for i := range servers {
		if servers[i].Running {
			listed = append(listed, servers[i].Control.Nav(servers[i].Name))
		}
	}

	return listed
}
