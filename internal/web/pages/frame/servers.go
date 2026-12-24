// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package frame

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/nicholas-fedor/gpsu/internal/web/ui"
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
		if tone := servers[i].Control.Attention; slices.Index(urgency, tone) > slices.Index(urgency, worst) {
			worst = tone
		}
	}

	return worst, nil
}
