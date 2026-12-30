// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/auth/authtest"
	"github.com/nicholas-fedor/gpsu/internal/backup"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/inventory"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/provider"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/status"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// session adapts an in-process fake BMC to [control.Session]. It can hold a
// panic for the first fan command until a condition holds.
type session struct {
	*fakebmc.Server

	// panicWhen makes the first fan command panic once it returns true. It
	// does nothing when unset.
	panicWhen func() bool

	// closed reports a closed session.
	closed atomic.Bool

	// panicked reports that the panic happened.
	panicked atomic.Bool

	// sends counts the requests sent.
	sends atomic.Int32
}

// logger discards every message.
type logger struct{}

// idleFleet accepts every server and runs none. It lets the tests store
// servers before the daemon starts.
type idleFleet struct{}

// failingListener is a listener whose Accept fails at once.
type failingListener struct {
	net.Listener
}

// errAccept is the failingListener's Accept error.
var errAccept = errors.New("accept failed")

// Send passes a request to the fake BMC. It panics first where configured.
//
// Parameters:
//   - ctx: cancellation.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response.
//   - error: the fake BMC's error.
func (s *session) Send(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	s.sends.Add(1)

	if s.panicWhen != nil && req.NetFn == ipmi.NetFnOEM && !s.panicked.Load() {
		for !s.panicWhen() {
			time.Sleep(time.Millisecond)
		}

		s.panicked.Store(true)
		panic("session failure")
	}

	return s.Server.Send(ctx, req)
}

// Close records that the controller closed its session.
//
// Parameters:
//   - ctx: unused.
//
// Returns:
//   - error: always nil.
func (s *session) Close(context.Context) error {
	s.closed.Store(true)

	return nil
}

// Debug discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (logger) Debug(context.Context, string, ...any) {}

// Trace discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (logger) Trace(context.Context, string, ...any) {}

// Info discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (logger) Info(context.Context, string, ...any) {}

// Warn discards a message.
//
// Parameters:
//   - ctx: unused.
//   - msg: unused.
//   - args: unused.
func (logger) Warn(context.Context, string, ...any) {}

// Add accepts a server.
//
// Parameters:
//   - spec: unused.
//
// Returns:
//   - error: always nil.
func (idleFleet) Add(*fleet.Spec) error { return nil }

// Replace accepts a server.
//
// Parameters:
//   - spec: unused.
//
// Returns:
//   - error: always nil.
func (idleFleet) Replace(*fleet.Spec) error { return nil }

// Remove accepts a server.
//
// Parameters:
//   - name: unused.
//
// Returns:
//   - error: always nil.
func (idleFleet) Remove(string) error { return nil }

// Names returns no names.
//
// Returns:
//   - []string: always nil.
func (idleFleet) Names() []string { return nil }

// Controller has no controller.
//
// Returns:
//   - *control.Controller: always nil.
//   - bool: always false.
func (idleFleet) Controller(string) (*control.Controller, bool) { return nil, false }

// Session has no session.
//
// Returns:
//   - control.Session: always nil.
//   - bool: always false.
func (idleFleet) Session(string) (control.Session, bool) { return nil, false }

// Accept fails.
//
// Returns:
//   - net.Conn: always nil.
//   - error: errAccept.
func (failingListener) Accept() (net.Conn, error) {
	return nil, errAccept
}

// fixture is a daemon over in-process fake BMCs. It has one per server name.
type fixture struct {
	// sessions are the servers' sessions by name.
	sessions map[string]*session

	// service is the daemon.
	service *Service

	// address receives each listener's address once it listens. The API's
	// comes first when there is one. The metrics listener's follows.
	address chan string
}

// newFixture returns a daemon over R730xd-like fake BMCs for each name. Each
// server is stored in the database with a sealed password.
//
// Parameters:
//   - names: the server names.
//
// Returns:
//   - *fixture: the fixture.
//   - config.Serve: a configuration for the servers that ticks once an hour.
func newFixture(t *testing.T, names ...string) (*fixture, config.Serve) {
	t.Helper()

	public, err := url.Parse("http://gpsu.example")
	require.NoError(t, err)

	fix := &fixture{sessions: make(map[string]*session), service: New(logger{}), address: make(chan string, 3)}
	cfg := config.Serve{
		API:           config.API{PublicURL: public, Listen: "127.0.0.1:0", TrustedProxies: nil},
		MetricsListen: "127.0.0.1:0",
		Store: config.Store{
			Driver: store.DriverSQLite, Path: filepath.Join(t.TempDir(), "gpsu.db"), URI: "",
		},
		Seal:    []config.Secret{{Ref: nil, Value: secret.Secret(strings.Repeat("k", 32))}},
		Backups: config.Backups{Dir: filepath.Join(t.TempDir(), "backups")},
	}

	for _, name := range names {
		fix.sessions[name] = &session{Server: fakebmc.New(fakebmc.Config{
			Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading(),
		})}
	}

	seed(t, &cfg, names...)

	fix.service.dial = func(cfg lanplus.Config) control.Session { return fix.sessions[cfg.Address] }
	listen := fix.service.listen
	fix.service.listen = func(ctx context.Context, network, address string) (net.Listener, error) {
		listener, err := listen(ctx, network, address)
		if err != nil {
			return nil, err
		}

		fix.address <- listener.Addr().String()

		return listener, nil
	}

	return fix, cfg
}

// seed stores a server for each name. Each one's host is its name. Its
// controller ticks once an hour.
//
// Parameters:
//   - t: the test.
//   - cfg: the configuration whose database and seal key keep the servers.
//   - names: the server names.
func seed(t *testing.T, cfg *config.Serve, names ...string) {
	t.Helper()

	_, stock := stockOf(t, cfg)
	hourly := time.Hour

	for _, name := range names {
		_, err := stock.Create(t.Context(), inventory.Actor{Subject: "test", Role: auth.RoleAdmin}, &inventory.Change{
			Password: "calvin",
			Settings: config.Server{
				Name: name, Host: name, Username: "root", Template: control.TemplateLegacy, Interval: &hourly,
			},
		})
		require.NoError(t, err)
	}
}

// stockOf returns the inventory over a configuration's database. Its fleet runs
// nothing. The database closes when the test ends.
//
// Parameters:
//   - t: the test.
//   - cfg: the configuration whose database and seal key keep the servers.
//
// Returns:
//   - *store.Store: the database.
//   - *inventory.Service: the inventory.
func stockOf(t *testing.T, cfg *config.Serve) (*store.Store, *inventory.Service) {
	t.Helper()

	database, err := store.Open(t.Context(), cfg.Store.Driver, cfg.Store.Path)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	keys, err := keyringOf(cfg.Seal)
	require.NoError(t, err)

	return database, inventory.New(inventory.Config{
		Store: database, Fleet: idleFleet{}, Keys: keys, Secrets: nil, Log: logger{}, Now: time.Now, Passive: false,
	})
}

// controlOf returns a server's controller configuration as the fixture
// stores it.
//
// Parameters:
//   - t: the test.
//   - name: the server's name.
//
// Returns:
//   - control.Config: the configuration.
func controlOf(t *testing.T, name string) control.Config {
	t.Helper()

	policy, err := control.Template(control.TemplateLegacy)
	require.NoError(t, err)

	return control.Config{
		Name: name, Sensors: control.DefaultSensors(), Policy: policy, Limits: config.DefaultLimits(),
		Interval: time.Hour, Passive: false,
	}
}

// start runs the daemon in the background.
//
// Parameters:
//   - ctx: ends the daemon.
//   - cfg: the configuration.
//
// Returns:
//   - chan error: receives Serve's result.
func (f *fixture) start(ctx context.Context, cfg config.Serve) chan error {
	result := make(chan error, 1)

	go func() { result <- f.service.Serve(ctx, &cfg) }()

	return result
}

// manual reports whether a server's fans are in manual mode.
//
// Parameters:
//   - name: the server.
//
// Returns:
//   - bool: true in manual mode.
func (f *fixture) manual(name string) bool {
	return f.sessions[name].Fans().Manual
}

// get fetches a path from the metrics listener.
//
// Parameters:
//   - t: the test.
//   - address: the listener's address.
//   - path: the path.
//
// Returns:
//   - int: the status code.
//   - string: the body.
func get(t *testing.T, address, path string) (int, string) {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+address+path, http.NoBody)
	require.NoError(t, err)

	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)

	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	return response.StatusCode, string(body)
}

// TestServeControlsAndReleases covers the daemon's life. Every server is taken
// over and the endpoints are served. On stop, every server is handed back and
// its session closed before Serve returns.
func TestServeControlsAndReleases(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a", "b")
	ctx, cancel := context.WithCancel(t.Context())
	result := fix.start(ctx, cfg)
	<-fix.address
	address := <-fix.address

	require.Eventually(t, func() bool { return fix.manual("a") && fix.manual("b") }, 5*time.Second, time.Millisecond)

	code, body := get(t, address, pathHealth)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "ok\n", body)

	require.Eventually(t, func() bool {
		code, _ := get(t, address, pathReady)

		return code == http.StatusOK
	}, 5*time.Second, time.Millisecond)

	_, body = get(t, address, pathMetrics)
	assert.Contains(t, body, `gpsu_mode{mode="manual",server="a"} 1`)
	assert.Contains(t, body, `gpsu_mode{mode="manual",server="b"} 1`)
	assert.Contains(t, body, "go_goroutines")
	assert.Contains(t, body, "gpsu_store_dropped_samples_total 0")
	assert.Contains(t, body, "gpsu_store_maintenance_failures_total 0")
	assert.Contains(t, body, `gpsu_ipmi_request_duration_seconds_count{command="0x30/0x30",server="a"}`)

	cancel()
	require.NoError(t, <-result)

	for name, link := range fix.sessions {
		assert.False(t, fix.manual(name), name)
		assert.True(t, link.closed.Load(), name)
	}

	past, err := store.Open(t.Context(), store.DriverSQLite, cfg.Store.Path)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, past.Close()) })

	events, err := past.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 4, "two servers added, then a start and a stop")
	assert.Equal(t, store.ActionStop, events[0].Action)
	assert.Equal(t, store.ActionStart, events[1].Action)
	assert.Equal(t, "2 servers", events[1].Detail)
}

// TestServePanicReleasesEveryServer covers one controller panicking while
// another holds its fans. Both end in auto mode. Serve reports the panic.
func TestServePanicReleasesEveryServer(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a", "b")
	fix.sessions["a"].panicWhen = func() bool { return fix.manual("b") }

	err := <-fix.start(t.Context(), cfg)
	require.ErrorIs(t, err, ErrPanic)

	assert.True(t, fix.sessions["a"].panicked.Load())
	assert.False(t, fix.manual("a"))
	assert.False(t, fix.manual("b"))
	assert.True(t, fix.sessions["b"].closed.Load())
}

// TestServeListenFails covers a listener that cannot start: Serve fails
// before any fan is touched.
func TestServeListenFails(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	cfg.MetricsListen = "127.0.0.1:-1"

	err := fix.service.Serve(t.Context(), &cfg)
	require.Error(t, err)
	assert.Zero(t, fix.sessions["a"].sends.Load())

	past, err := store.Open(t.Context(), store.DriverSQLite, cfg.Store.Path)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, past.Close()) })

	events, err := past.Events(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, events, 1, "nothing started, so nothing stopped")
	assert.Equal(t, inventory.ActionAdd, events[0].Action)
}

// TestServeHistoryFails covers a history database that cannot be opened:
// Serve fails before any fan is touched.
func TestServeHistoryFails(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	blocker := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(blocker, nil, 0o600))
	cfg.Store.Path = filepath.Join(blocker, "gpsu.db")

	err := fix.service.Serve(t.Context(), &cfg)
	require.Error(t, err)
	assert.Zero(t, fix.sessions["a"].sends.Load())
}

// TestServeListenerFails covers a listener that fails while serving. Every
// controller stops and hands back. Serve reports it.
func TestServeListenerFails(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	fix.service.listen = func(ctx context.Context, network, address string) (net.Listener, error) {
		listener, err := (&net.ListenConfig{}).Listen(ctx, network, address)
		if err != nil {
			return nil, err
		}

		return failingListener{Listener: listener}, nil
	}

	err := fix.service.Serve(t.Context(), &cfg)
	require.ErrorIs(t, err, ErrListener)
	require.ErrorIs(t, err, errAccept)
	assert.False(t, fix.manual("a"))
}

// TestServeSkipsBrokenServer covers a stored server that does not resolve.
// It is left out. The other servers still run.
func TestServeSkipsBrokenServer(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")

	database, err := store.Open(t.Context(), cfg.Store.Driver, cfg.Store.Path)
	require.NoError(t, err)
	require.NoError(t, database.CreateServer(t.Context(), &store.Server{
		Created: time.Now(), Updated: time.Now(), Name: "broken", Settings: `{"template": "loud"}`, KeyID: "",
		CreatedBy: "test", UpdatedBy: "test", SealedPassword: []byte("x"),
	}))
	require.NoError(t, database.Close())

	ctx, cancel := context.WithCancel(t.Context())
	result := fix.start(ctx, cfg)
	<-fix.address
	<-fix.address

	require.Eventually(t, func() bool { return fix.manual("a") }, 5*time.Second, time.Millisecond)

	cancel()
	require.NoError(t, <-result)
}

// TestRecordersFanOut covers every recorder receiving each sample.
func TestRecordersFanOut(t *testing.T) {
	t.Parallel()

	first, second := status.NewTracker(time.Now), status.NewTracker(time.Now)
	first.Watch("a", time.Second)
	second.Watch("a", time.Second)
	recorders{first, second}.Record("a", &control.Sample{})

	assert.Empty(t, first.Stale())
	assert.Empty(t, second.Stale())
}

// TestServeAPI covers the API served beside the controllers. A bearer token
// reads the servers' live state. On stop the API closes after the fans are
// handed back.
func TestServeAPI(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	issuer := authtest.New(t)
	public := cfg.API.PublicURL

	past, err := store.Open(t.Context(), store.DriverSQLite, cfg.Store.Path)
	require.NoError(t, err)

	keys, err := keyringOf(cfg.Seal)
	require.NoError(t, err)

	require.NoError(t, provider.New(provider.Config{
		Store: past, Live: auth.NewLive(), Secrets: nil, Log: logger{}, Keys: keys, Now: time.Now, Check: nil,
		PublicURL: public.String(),
	}).Save(t.Context(), "admin", &provider.Change{
		SecretVault: nil, Secret: "secret", Name: "", Issuer: issuer.Issuer(), ClientID: "web",
		CLI:   []provider.Client{{Issuer: issuer.Issuer(), ClientID: "cli"}},
		Roles: provider.Roles{Admins: nil, Operators: nil, Viewers: []string{"viewers"}}, ConfirmIssuer: false,
	}))

	// The user signed in with a browser before. Command-line tokens require
	// that.

	_, _, err = past.SeeUser(t.Context(), store.Sighting{Subject: "u", Name: "", Email: "", GroupRole: ""}, time.Now())
	require.NoError(t, err)
	require.NoError(t, past.Close())

	ctx, cancel := context.WithCancel(t.Context())
	result := fix.start(ctx, cfg)
	apiAddress := <-fix.address
	<-fix.address

	token := issuer.Sign(t, map[string]any{"sub": "u", "aud": "cli", "groups": []string{"viewers"}})

	require.Eventually(t, func() bool {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
			"http://"+apiAddress+"/api/v1/servers/a", http.NoBody)
		if err != nil {
			return false
		}

		request.Host = "gpsu.example"
		request.Header.Set("Authorization", "Bearer "+token)

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			return false
		}

		defer response.Body.Close()

		body, err := io.ReadAll(response.Body)

		return err == nil && response.StatusCode == http.StatusOK && strings.Contains(string(body), `"mode":"manual"`)
	}, 5*time.Second, 10*time.Millisecond)

	cancel()
	require.NoError(t, <-result)
	assert.False(t, fix.manual("a"))
}

// TestServeAPIListenFails covers an API listener that cannot bind: Serve
// fails before any fan is touched.
func TestServeAPIListenFails(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	public, err := url.Parse("http://gpsu.example")
	require.NoError(t, err)

	cfg.API = config.API{PublicURL: public, Listen: "127.0.0.1:-1", TrustedProxies: nil}

	err = fix.service.Serve(t.Context(), &cfg)
	require.Error(t, err)
	assert.Zero(t, fix.sessions["a"].sends.Load())
}

// TestBackups covers the backup service the daemon schedules. It writes its
// backups to the configured directory.
func TestBackups(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t)

	past, err := openHistory(t.Context(), cfg.Store, logger{}, time.Now, prometheus.NewRegistry(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { past.close(context.WithoutCancel(t.Context())) })

	made, err := fix.service.backups(&cfg, past.store, past.plans, nil, nil).Create(t.Context(), backup.KindManual)
	require.NoError(t, err)

	_, err = os.Stat(filepath.Join(cfg.Backups.Dir, made.ID+".gpsu"))
	require.NoError(t, err)
}

// TestBeforeUpgrade covers the hook that backs the database up before its
// schema is upgraded. It writes a before-upgrade backup. A backup that
// cannot be written stops the upgrade.
func TestBeforeUpgrade(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t)

	past, err := openHistory(t.Context(), cfg.Store, logger{}, time.Now, prometheus.NewRegistry(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { past.close(context.WithoutCancel(t.Context())) })

	upgrade := store.Upgrade{From: 1, To: 2}
	require.NoError(t, fix.service.beforeUpgrade(&cfg)(t.Context(), past.store, upgrade))

	entries, err := os.ReadDir(cfg.Backups.Dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Contains(t, entries[0].Name(), "-before-upgrade")

	blocker := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(blocker, nil, 0o600))

	cfg.Backups.Dir = filepath.Join(blocker, "backups")
	require.Error(t, fix.service.beforeUpgrade(&cfg)(t.Context(), past.store, upgrade))
}
