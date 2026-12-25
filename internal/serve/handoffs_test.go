// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"database/sql"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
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

	// idracs are the addresses in order. A warning about no iDRAC adds "".
	idracs []string

	// mu guards idracs.
	mu sync.Mutex
}

// Warn keeps the iDRAC a warning names.
//
// Parameters:
//   - args: the key-value pairs.
func (w *warnings) Warn(_ context.Context, _ string, args ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()

	address := ""
	if at := slices.Index(args, any(keyBMC)); at >= 0 {
		address = args[at+1].(string) //nolint:forcetypeassert // An address is a string.
	}

	w.idracs = append(w.idracs, address)
}

// named returns the iDRACs that warnings named so far.
//
// Returns:
//   - []string: the addresses in order.
func (w *warnings) named() []string {
	w.mu.Lock()
	defer w.mu.Unlock()

	return slices.Clone(w.idracs)
}

// handoffsIn returns the handoffs in a store.
//
// Parameters:
//   - t: the test.
//   - database: the store.
//
// Returns:
//   - []store.Handoff: the handoffs by address.
func handoffsIn(t *testing.T, database *store.Store) []store.Handoff {
	t.Helper()

	due, err := database.Handoffs(t.Context())
	assert.NoError(t, err)

	return due
}

// change runs a statement on a server's SQLite database over a connection of its
// own.
//
// Parameters:
//   - t: the test.
//   - cfg: names the database.
//   - statement: the statement.
func change(t *testing.T, cfg *config.Serve, statement string) {
	t.Helper()

	database, err := sql.Open("sqlite", cfg.Store.Path)
	require.NoError(t, err)
	_, err = database.ExecContext(t.Context(), statement)
	require.NoError(t, err)
	require.NoError(t, database.Close())
}

// TestResumeWarns covers a stored handoff at an iDRAC that no server uses. gpsu
// has no login for it. A warning names the iDRAC before gpsu forgets it. One at
// the iDRAC of a server in active mode stays stored.
func TestResumeWarns(t *testing.T) {
	t.Parallel()

	_, cfg := newFixture(t, "active")
	database, _ := stockOf(t, &cfg)

	require.NoError(t, database.SaveHandoffs(t.Context(), []store.Handoff{
		{Address: "active.example", Server: "active"}, {Address: "removed.example", Server: "old"},
	}))

	log := &warnings{}
	book := newHandoffBook(database, log, rosterOf(t, controlOf(t, "active")))

	require.NoError(t, book.load(t.Context()))
	book.resume(t.Context())
	require.True(t, book.write(t.Context()))
	assert.Equal(t, []string{"removed.example"}, log.named())
	assert.Equal(t, []store.Handoff{{Address: "active.example", Server: "active"}}, handoffsIn(t, database))
}

// TestHandoffWriteRetried covers a handoff that becomes due while the store can't
// take it. gpsu stores it once the store answers. Nothing else has to change
// before that.
func TestHandoffWriteRetried(t *testing.T) {
	t.Parallel()

	_, cfg := newFixture(t, "a")

	synctest.Test(t, func(t *testing.T) {
		database, _ := stockOf(t, &cfg)
		log := &warnings{}
		servers := rosterOf(t, controlOf(t, "a"))
		book := newHandoffBook(database, log, servers)

		change(t, &cfg, "ALTER TABLE handoffs RENAME TO away")

		defer book.start(t.Context())()

		synctest.Wait()
		require.NoError(t, servers.fleet.ResumeHandoff("a", "a.example", ipmi.GUID{}))
		book.wake()
		synctest.Wait()
		assert.Len(t, log.named(), 2, "neither the first write nor the one for the change worked")

		change(t, &cfg, "ALTER TABLE away RENAME TO handoffs")
		assert.Empty(t, handoffsIn(t, database))
		time.Sleep(handoffWriteRetry)
		synctest.Wait()
		assert.Equal(t, []store.Handoff{{Address: "a.example", Server: "a"}}, handoffsIn(t, database))
	})
}

// TestHandoffStoredWhileStopping covers a handoff that fails while gpsu stops. gpsu
// stores it at once. It doesn't wait for the other controllers to stop first.
func TestHandoffStoredWhileStopping(t *testing.T) {
	t.Parallel()

	database, servers := openStore(t), rosterOf(t, controlOf(t, "a"))
	book := newHandoffBook(database, logger{}, servers)
	ctx, cancel := context.WithCancel(t.Context())

	defer book.start(ctx)()

	cancel()
	require.NoError(t, servers.fleet.ResumeHandoff("a", "a.example", ipmi.GUID{}))
	book.wake()
	assert.Eventually(t, func() bool { return len(handoffsIn(t, database)) == 1 }, 5*time.Second, time.Millisecond)
}

// TestHandoffKeepsGUID covers the GUID of an iDRAC whose handoff is due. gpsu stores it
// and has it again after a restart.
func TestHandoffKeepsGUID(t *testing.T) {
	t.Parallel()

	guid := ipmi.GUID{1, 2, 3}
	database := openStore(t)
	stored := []store.Handoff{{Address: "a.example", Server: "a", GUID: guid}}

	require.NoError(t, database.SaveHandoffs(t.Context(), stored))

	servers := rosterOf(t, controlOf(t, "a"))
	book := newHandoffBook(database, logger{}, servers)

	require.NoError(t, book.load(t.Context()))
	book.resume(t.Context())

	due := servers.fleet.Handoffs()
	require.Len(t, due, 1)
	assert.Equal(t, guid, due[0].GUID)
	require.True(t, book.write(t.Context()))
	assert.Equal(t, stored, handoffsIn(t, database))
}

// TestHandoffStoredLast covers a handoff that fails just before gpsu has stopped.
// The last write stores it. A warning names its iDRAC. Another names the iDRAC of a
// handoff that never resumed.
func TestHandoffStoredLast(t *testing.T) {
	t.Parallel()

	database, servers, log := openStore(t), rosterOf(t, controlOf(t, "a")), &warnings{}
	book := newHandoffBook(database, log, servers)
	stop := book.start(t.Context())

	book.mu.Lock()

	book.waiting = []store.Handoff{{Address: "stopped.example", Server: "stopped"}}

	book.mu.Unlock()

	require.NoError(t, servers.fleet.ResumeHandoff("a", "a.example", ipmi.GUID{}))
	stop()
	assert.Len(t, handoffsIn(t, database), 2)
	assert.ElementsMatch(t, []string{"a.example", "stopped.example"}, log.named())
}

// TestServeResumesHandoff covers a BMC that stops answering before gpsu stops. It
// still doesn't answer when gpsu starts again in active mode. The handoff stays
// stored all that time. The server then switches to passive mode, and the BMC
// answers. gpsu hands the fans off and forgets the handoff.
func TestServeResumesHandoff(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	every := 50 * time.Millisecond
	link := fix.sessions["a"]

	database, stock := stockOf(t, &cfg)
	settings := config.Server{Host: "a", Username: "root", Template: control.TemplateLegacy, Interval: &every}

	for _, start := range []struct {
		during  func()
		name    string
		passive bool
	}{
		{name: "in control", during: func() {
			require.Eventually(t, func() bool { return link.Fans().Speed > 0 }, 5*time.Second, time.Millisecond)
			link.Drop(1 << 20)
		}},
		{name: "never answers", during: func() {
			sent := link.sends.Load()

			require.Eventually(t, func() bool { return link.sends.Load() > sent+3 }, 5*time.Second, time.Millisecond)
		}},
		{name: "passive", passive: true, during: func() {
			link.Drop(0)
			assert.Eventually(t, func() bool { return !fix.manual("a") }, 10*time.Second, time.Millisecond)
			assert.Eventually(t, func() bool { return len(handoffsIn(t, database)) == 0 }, 5*time.Second, time.Millisecond)
		}},
	} {
		settings.Passive = start.passive

		_, err := stock.Update(t.Context(), inventory.Actor{Subject: "test", Role: auth.RoleAdmin}, "a",
			&inventory.Change{Password: "", Settings: settings})
		require.NoError(t, err)

		ctx, cancel := context.WithCancel(t.Context())
		result := fix.start(ctx, cfg)
		<-fix.address
		<-fix.address
		start.during()
		cancel()
		require.NoError(t, <-result, start.name)

		if !start.passive {
			assert.True(t, fix.manual("a"), start.name)
			assert.Equal(t, []store.Handoff{{Address: "a", Server: "a"}}, handoffsIn(t, database), start.name)
		}
	}
}

// TestHandoffKeptWithoutStart covers a start that fails before any controller
// runs. gpsu never reached the iDRAC, so the handoff is still due at the next
// start.
func TestHandoffKeptWithoutStart(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	database, _ := stockOf(t, &cfg)
	stored := store.Handoff{Address: "a", Server: "a"}

	require.NoError(t, database.SaveHandoffs(t.Context(), []store.Handoff{stored}))

	cfg.MetricsListen = "127.0.0.1:99999"

	require.Error(t, fix.service.Serve(t.Context(), &cfg))
	assert.Zero(t, fix.sessions["a"].sends.Load())
	assert.Equal(t, []store.Handoff{stored}, handoffsIn(t, database))
}

// TestHandoffAtSameIDRAC covers a stored handoff that waits for a server to join
// at its iDRAC. That server is removed while the handoff is due. It is added
// again under another name. The new server shows that the handoff is due.
// It stays stored, so a restart resumes it. gpsu forgets it once the new server
// commands the fans in active mode.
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

	require.NoError(t, past.store.SaveHandoffs(t.Context(), []store.Handoff{{Address: "bmc.example", Server: "old"}}))
	require.NoError(t, held.handoffs.load(t.Context()))
	held.handoffs.resume(t.Context())
	require.NoError(t, servers.Add(at("old", true)))
	require.Error(t, servers.Remove("old"), "the handoff is still due")

	require.NoError(t, servers.Add(at("new", true)))

	listed, ok := hub.Server("new")
	require.True(t, ok)
	assert.True(t, listed.HandoffDue)

	require.NoError(t, servers.Replace(at("new", false)))
	require.True(t, held.handoffs.write(t.Context()))
	assert.Equal(t, []store.Handoff{{Address: "bmc.example", Server: "old"}}, handoffsIn(t, past.store),
		"gpsu set the fans as the old server")

	listed, ok = hub.Server("new")
	require.True(t, ok)
	assert.False(t, listed.HandoffDue)

	ctx, cancel := context.WithCancel(t.Context())

	var running sync.WaitGroup

	running.Go(func() { servers.Run(ctx) })
	defer held.handoffs.start(t.Context())()

	assert.Eventually(t, func() bool { return len(handoffsIn(t, past.store)) == 0 }, 5*time.Second, time.Millisecond)
	cancel()
	running.Wait()
}

// TestHandoffsUnread covers a database that can't say which handoffs are due.
// gpsu then doesn't start. It would otherwise leave fans at a speed without
// saying so.
func TestHandoffsUnread(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	change(t, &cfg, "DROP TABLE handoffs")

	// A gpsu that starts all the same runs until the deadline.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	require.ErrorContains(t, fix.service.Serve(ctx, &cfg), "store: read handoffs")
	assert.Zero(t, fix.sessions["a"].sends.Load())
}

// TestResume covers which stored handoffs gpsu resumes. A server must use the
// iDRAC. It can have another name than the stored one. No server shows a handoff at
// the iDRAC of a server in active mode. That handoff still stays stored. One at an
// iDRAC that no server uses waits until every stored server has started. gpsu then
// forgets it.
func TestResume(t *testing.T) {
	t.Parallel()

	_, cfg := newFixture(t, "stopped")

	database, _ := stockOf(t, &cfg)

	passive, moved, renamed := controlOf(t, "passive"), controlOf(t, "moved"), controlOf(t, "renamed")
	passive.Passive, moved.Passive, renamed.Passive = true, true, true

	require.NoError(t, database.SaveHandoffs(t.Context(), []store.Handoff{
		{Address: "passive.example", Server: "passive"},
		{Address: "active.example", Server: "active"},
		{Address: "old.example", Server: "moved"},
		{Address: "removed.example", Server: "removed"},
		{Address: "renamed.example", Server: "removed"},
		{Address: "stopped", Server: "stopped"},
	}))

	servers := rosterOf(t, passive, moved, renamed, controlOf(t, "active"))
	book := newHandoffBook(database, logger{}, servers)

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

	require.True(t, book.write(t.Context()))
	assert.Len(t, handoffsIn(t, database), 6, "the ones that wait stay stored")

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
	require.True(t, book.write(t.Context()))
	assert.Equal(t, []store.Handoff{
		{Address: "active.example", Server: "active"},
		{Address: "passive.example", Server: "passive"},
		{Address: "renamed.example", Server: "removed"},
		{Address: "stopped", Server: "stopped"},
	}, handoffsIn(t, database))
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
	book := newHandoffBook(database, logger{}, servers)
	stored := store.Handoff{Address: "bmc.example", Server: "stopped"}

	require.NoError(t, database.SaveHandoffs(t.Context(), []store.Handoff{stored}))
	require.NoError(t, book.load(t.Context()))
	book.resume(t.Context())
	assert.Equal(t, []store.Handoff{stored}, book.waiting)

	other := &fleet.Spec{Session: lanplus.Config{Address: "bmc.example"}, Control: controlOf(t, "other")}
	moved := &fleet.Spec{Session: lanplus.Config{Address: "new.example"}, Control: controlOf(t, "stopped")}

	require.NoError(t, servers.fleet.Add(other))
	book.resume(t.Context())
	assert.Empty(t, book.waiting, "a server uses the iDRAC again")

	require.NoError(t, servers.fleet.Add(moved))
	book.resume(t.Context())
	require.True(t, book.write(t.Context()))
	assert.Equal(t, []store.Handoff{stored}, handoffsIn(t, database))
}
