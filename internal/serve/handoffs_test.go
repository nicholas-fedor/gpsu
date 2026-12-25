// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"database/sql"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
)

// warnings keeps the iDRACs that warnings named. It discards everything else.
type warnings struct {
	logger

	// idracs are the addresses in order.
	idracs []string
}

// Warn keeps the iDRAC a warning names.
//
// Parameters:
//   - args: the key-value pairs.
func (w *warnings) Warn(_ context.Context, _ string, args ...any) {
	if at := slices.Index(args, any(keyBMC)); at >= 0 {
		w.idracs = append(w.idracs, args[at+1].(string)) //nolint:forcetypeassert // An address is a string.
	}
}

// TestResumeWarns covers a stored handoff at an iDRAC that no server uses. gpsu
// has no login for it. A warning names the iDRAC before gpsu forgets it. One that
// gpsu controls again needs none.
func TestResumeWarns(t *testing.T) {
	t.Parallel()

	_, cfg := newFixture(t, "active")
	database, _ := stockOf(t, &cfg)

	for _, address := range []string{"active.example", "removed.example"} {
		require.NoError(t, database.SaveHandoff(t.Context(), store.Handoff{Address: address, Server: "old"}))
	}

	log := &warnings{}
	book := &handoffBook{store: database, log: log, servers: rosterOf(t, controlOf(t, "active")), waiting: nil}

	require.NoError(t, book.load(t.Context()))
	book.resume(t.Context())
	assert.Equal(t, []string{"removed.example"}, log.idracs)

	due, err := database.Handoffs(t.Context())
	require.NoError(t, err)
	assert.Empty(t, due)
}

// TestServeResumesHandoff covers a BMC that stops answering before gpsu stops.
// The server then switches to passive mode with a login that can't send fan
// commands. gpsu starts again once the BMC answers. It hands the fans off as an
// administrator and then forgets the handoff.
func TestServeResumesHandoff(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	every := 50 * time.Millisecond
	link := fix.sessions["a"]

	database, stock := stockOf(t, &cfg)
	settings := config.Server{Host: "a", Username: "root", Template: control.TemplateLegacy, Interval: &every}

	var asked []ipmi.Privilege

	dial := fix.service.dial
	fix.service.dial = func(cfg lanplus.Config) control.Session {
		asked = append(asked, cfg.Privilege)

		return dial(cfg)
	}

	for _, passive := range []bool{false, true} {
		if settings.Passive = passive; passive {
			settings.Privilege = "user"
		}

		_, err := stock.Update(t.Context(), inventory.Actor{Subject: "test", Role: auth.RoleAdmin}, "a",
			&inventory.Change{Password: "", Settings: settings})
		require.NoError(t, err)

		ctx, cancel := context.WithCancel(t.Context())
		result := fix.start(ctx, cfg)
		<-fix.address
		<-fix.address

		if passive {
			assert.Eventually(t, func() bool { return !fix.manual("a") }, 10*time.Second, time.Millisecond)
			assert.Eventually(t, func() bool {
				due, dueErr := database.Handoffs(t.Context())

				return dueErr == nil && len(due) == 0
			}, 5*time.Second, time.Millisecond)
		} else {
			require.Eventually(t, func() bool { return link.Fans().Speed > 0 }, 5*time.Second, time.Millisecond)
			link.Drop(1 << 20)
		}

		cancel()
		require.NoError(t, <-result)

		if !passive {
			assert.True(t, fix.manual("a"))

			due, dueErr := database.Handoffs(t.Context())
			require.NoError(t, dueErr)
			assert.Equal(t, []store.Handoff{{Address: "a", Server: "a"}}, due)
			link.Drop(0)
		}
	}

	assert.Equal(t, []ipmi.Privilege{
		ipmi.PrivilegeAdministrator, ipmi.PrivilegeUser, ipmi.PrivilegeAdministrator,
	}, asked)
}

// TestHandoffKeptWithoutStart covers a start that fails before any controller
// runs. gpsu never reached the iDRAC, so the handoff is still due at the next
// start.
func TestHandoffKeptWithoutStart(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	database, _ := stockOf(t, &cfg)
	stored := store.Handoff{Address: "a", Server: "a"}

	require.NoError(t, database.SaveHandoff(t.Context(), stored))

	cfg.MetricsListen = "127.0.0.1:99999"

	require.Error(t, fix.service.Serve(t.Context(), &cfg))
	assert.Zero(t, fix.sessions["a"].sends.Load())

	due, err := database.Handoffs(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []store.Handoff{stored}, due)
}

// TestHandoffAtSameIDRAC covers a stored handoff that waits for a server to join
// at its iDRAC. That server is removed while the handoff is due. It is added
// again under another name. The new server shows that the handoff is due.
// It stays stored, so a restart resumes it. gpsu forgets it once it controls the
// fans under the new name.
func TestHandoffAtSameIDRAC(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "bmc.example")

	past, err := openHistory(t.Context(), cfg.Store, logger{}, time.Now, prometheus.NewRegistry(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { past.close(context.WithoutCancel(t.Context())) })

	held := fix.service.serversOf(&cfg, past, nil, nil)
	hub := live.New(nil, held.running.HandoffDue)
	fix.service.fleetOf(t.Context(), func(error) {}, prometheus.NewRegistry(), held, hub, nil, nil)

	servers := held.running.fleet

	// at returns a server at the one iDRAC.
	at := func(name string, passive bool) *fleet.Spec {
		server := controlOf(t, name)
		server.Passive = passive

		return &fleet.Spec{Session: lanplus.Config{Address: "bmc.example"}, Control: server}
	}

	require.NoError(t, past.store.SaveHandoff(t.Context(), store.Handoff{Address: "bmc.example", Server: "old"}))
	require.NoError(t, held.handoffs.load(t.Context()))
	held.handoffs.resume(t.Context())
	require.NoError(t, servers.Add(at("old", true)))
	require.Error(t, servers.Remove("old"), "the handoff is still due")

	require.NoError(t, servers.Add(at("new", true)))

	listed, ok := hub.Server("new")
	require.True(t, ok)
	assert.True(t, listed.HandoffDue)

	due, err := past.store.Handoffs(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []store.Handoff{{Address: "bmc.example", Server: "old"}}, due)

	require.NoError(t, servers.Replace(at("new", false)))

	listed, ok = hub.Server("new")
	require.True(t, ok)
	assert.False(t, listed.HandoffDue)

	ctx, cancel := context.WithCancel(t.Context())

	var running sync.WaitGroup

	running.Go(func() { servers.Run(ctx) })
	assert.Eventually(t, func() bool {
		due, dueErr := past.store.Handoffs(t.Context())

		return dueErr == nil && len(due) == 0
	}, 5*time.Second, time.Millisecond)
	cancel()
	running.Wait()
}

// TestHandoffsUnread covers a database that can't say which handoffs are due.
// gpsu then doesn't start. It would otherwise leave fans at a speed without
// saying so.
func TestHandoffsUnread(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	database, err := sql.Open("sqlite", cfg.Store.Path)
	require.NoError(t, err)
	_, err = database.ExecContext(t.Context(), "DROP TABLE handoffs")
	require.NoError(t, err)
	require.NoError(t, database.Close())

	// A gpsu that starts all the same runs until the deadline.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	require.ErrorContains(t, fix.service.Serve(ctx, &cfg), "store: read handoffs")
	assert.Zero(t, fix.sessions["a"].sends.Load())
}

// TestResume covers which stored handoffs gpsu resumes. A server in passive mode
// must use the iDRAC. It can have another name than the stored one. gpsu forgets
// a handoff at an iDRAC it controls. One at an iDRAC that no server uses waits
// until every stored server has started. gpsu then forgets it too.
func TestResume(t *testing.T) {
	t.Parallel()

	_, cfg := newFixture(t, "stopped")

	database, _ := stockOf(t, &cfg)

	passive, moved, renamed := controlOf(t, "passive"), controlOf(t, "moved"), controlOf(t, "renamed")
	passive.Passive, moved.Passive, renamed.Passive = true, true, true

	for _, due := range []store.Handoff{
		{Address: "passive.example", Server: "passive"},
		{Address: "active.example", Server: "active"},
		{Address: "old.example", Server: "moved"},
		{Address: "removed.example", Server: "removed"},
		{Address: "renamed.example", Server: "removed"},
		{Address: "stopped", Server: "stopped"},
	} {
		require.NoError(t, database.SaveHandoff(t.Context(), due))
	}

	servers := rosterOf(t, passive, moved, renamed, controlOf(t, "active"))
	book := &handoffBook{store: database, log: logger{}, servers: servers, waiting: nil}

	require.NoError(t, book.load(t.Context()))
	book.resume(t.Context())

	assert.True(t, servers.fleet.HandoffDue("passive"))
	assert.True(t, servers.fleet.HandoffDue("renamed"))
	assert.False(t, servers.fleet.HandoffDue("active"))
	assert.False(t, servers.fleet.HandoffDue("moved"))

	assert.Equal(t, []store.Handoff{
		{Address: "old.example", Server: "moved"},
		{Address: "removed.example", Server: "removed"},
		{Address: "stopped", Server: "stopped"},
	}, book.waiting)

	other, started := controlOf(t, "other"), controlOf(t, "stopped")
	started.Passive = true

	for _, server := range []*fleet.Spec{
		{Session: lanplus.Config{Address: "other.example"}, Control: other},
		{Session: lanplus.Config{Address: "stopped"}, Control: started},
	} {
		assert.False(t, servers.fleet.HandoffDue("stopped"))
		require.NoError(t, servers.fleet.Add(server))
		book.resume(t.Context())
	}

	assert.True(t, servers.fleet.HandoffDue("stopped"), "the server started since")
	assert.Empty(t, book.waiting)

	due, err := database.Handoffs(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []store.Handoff{
		{Address: "passive.example", Server: "passive"},
		{Address: "renamed.example", Server: "removed"},
		{Address: "stopped", Server: "stopped"},
	}, due)
}

// TestHandoffSuperseded covers a stored handoff whose server couldn't start.
// Another server controls the same iDRAC meanwhile and leaves a handoff of its
// own. The first server then starts at another iDRAC. That doesn't forget the
// newer handoff.
func TestHandoffSuperseded(t *testing.T) {
	t.Parallel()

	_, cfg := newFixture(t, "stopped")

	database, _ := stockOf(t, &cfg)

	servers := rosterOf(t)
	book := &handoffBook{store: database, log: logger{}, servers: servers, waiting: nil}
	stored := store.Handoff{Address: "bmc.example", Server: "stopped"}

	require.NoError(t, database.SaveHandoff(t.Context(), stored))
	require.NoError(t, book.load(t.Context()))
	book.resume(t.Context())
	assert.Equal(t, []store.Handoff{stored}, book.waiting)

	other := &fleet.Spec{Session: lanplus.Config{Address: "bmc.example"}, Control: controlOf(t, "other")}
	moved := &fleet.Spec{Session: lanplus.Config{Address: "new.example"}, Control: controlOf(t, "stopped")}

	require.NoError(t, servers.fleet.Add(other))
	book.resume(t.Context())

	due, err := database.Handoffs(t.Context())
	require.NoError(t, err)
	assert.Empty(t, due, "gpsu controls the fans again")

	book.save(t.Context(), other)
	require.NoError(t, servers.fleet.Add(moved))
	book.resume(t.Context())

	due, err = database.Handoffs(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []store.Handoff{{Address: "bmc.example", Server: "other"}}, due)
}
