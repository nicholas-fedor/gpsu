// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/inventory/mocks"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// warning is one warning logged.
type warning struct {
	// err is the error it names, or nil.
	err error

	// message is its message.
	message string

	// server is the server it names, or "".
	server string
}

// warnings keeps the warnings logged.
type warnings struct {
	// entries are the warnings in order.
	entries []warning

	// mu guards entries.
	mu sync.Mutex
}

// errBroken stands in for a store or fleet that fails.
var errBroken = errors.New("broken")

// admin is an admin who changes servers.
var admin = Actor{Subject: "sam", Role: auth.RoleAdmin}

// Debug discards a message.
func (*warnings) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (*warnings) Info(context.Context, string, ...any) {}

// Warn records a message with the server and the error it names.
//
// Parameters:
//   - ctx: unused.
//   - msg: the message.
//   - args: pairs of a log key and its value.
func (w *warnings) Warn(_ context.Context, msg string, args ...any) {
	entry := warning{err: nil, message: msg, server: ""}

	for pair := range slices.Chunk(args, 2) {
		switch pair[0] {
		case keyServer:
			entry.server, _ = pair[1].(string)
		case keyError:
			entry.err, _ = pair[1].(error)
		default:
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	w.entries = append(w.entries, entry)
}

// last returns the newest warning.
//
// Parameters:
//   - t: the test. It fails when nothing was logged.
//
// Returns:
//   - warning: the warning.
func (w *warnings) last(t *testing.T) warning {
	t.Helper()

	w.mu.Lock()
	defer w.mu.Unlock()

	require.NotEmpty(t, w.entries)

	return w.entries[len(w.entries)-1]
}

// logged returns the messages of the warnings logged.
//
// Returns:
//   - []string: the messages in order.
func (w *warnings) logged() []string {
	w.mu.Lock()
	defer w.mu.Unlock()

	messages := make([]string, 0, len(w.entries))
	for _, entry := range w.entries {
		messages = append(messages, entry.message)
	}

	return messages
}

// fixture is a service over a SQLite store and a mocked fleet.
type fixture struct {
	// service is the service.
	service *Service

	// database keeps the servers.
	database *store.Store

	// fleet is the mocked fleet.
	fleet *mocks.MockFleet

	// log keeps the warnings.
	log *warnings
}

// newFixture returns a service over a fresh SQLite database.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fixture: the service.
func newFixture(t *testing.T) *fixture {
	t.Helper()

	database, err := store.Open(t.Context(), store.DriverSQLite, filepath.Join(t.TempDir(), "gpsu.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	running, log := mocks.NewMockFleet(t), &warnings{entries: nil, mu: sync.Mutex{}}
	running.EXPECT().Controller(mock.Anything).Return(nil, false).Maybe()

	return &fixture{
		database: database, fleet: running, log: log,
		service: New(Config{
			Store: database, Fleet: running, Keys: keyring(t, "a"), Secrets: nil, Log: log, Now: time.Now,
			Passive: false,
		}),
	}
}

// key derives a seal key from a repeated character.
//
// Parameters:
//   - t: the test.
//   - character: the character repeated into the key.
//
// Returns:
//   - *seal.Key: the key.
func key(t *testing.T, character string) *seal.Key {
	t.Helper()

	derived, err := seal.NewKey(secret.Secret(strings.Repeat(character, 32)))
	require.NoError(t, err)

	return derived
}

// keyring returns a keyring of one key made of a repeated character.
//
// Parameters:
//   - t: the test.
//   - character: the character repeated into the key.
//
// Returns:
//   - *seal.Keyring: the keyring.
func keyring(t *testing.T, character string) *seal.Keyring {
	t.Helper()

	return seal.NewKeyring(key(t, character))
}

// settings returns a server's settings that set only what has no default.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - config.Server: the settings.
func settings(name string) config.Server {
	return config.Server{
		Limits: config.LimitOverrides{}, Timeout: nil, Sensors: nil, Interval: nil, Hysteresis: nil,
		PasswordVault: nil, Name: name, Host: name + ".example", Username: "gpsu", Template: control.TemplateQuiet,
		Privilege: "", CipherSuites: nil, Passive: false,
	}
}

// add stores a server and lets the mocked fleet start it.
//
// Parameters:
//   - t: the test.
//   - f: the fixture.
//   - name: the server's name.
func add(t *testing.T, f *fixture, name string) {
	t.Helper()

	f.fleet.EXPECT().Add(mock.Anything).Return(nil).Once()

	_, err := f.service.Create(t.Context(), admin, &Change{Password: "calvin", Settings: settings(name)})
	require.NoError(t, err)
}

// TestGetAndListUnreadable covers a stored server whose settings do not
// parse. It still reads by its name with why. One unreadable server never
// hides the others.
func TestGetAndListUnreadable(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	require.NoError(t, f.database.CreateServer(t.Context(), &store.Server{
		Created: time.Now(), Updated: time.Now(), Name: "r730xd", Settings: "{", KeyID: "", CreatedBy: "sam",
		UpdatedBy: "sam", SealedPassword: nil,
	}))

	found, err := f.service.Get(t.Context(), "r730xd")
	require.NoError(t, err)
	assert.Equal(t, "r730xd", found.Settings.Name)
	assert.Equal(t, problemUnreadable, found.Problem)
	assert.False(t, found.Running)

	add(t, f, "r720")

	servers, err := f.service.List(t.Context())
	require.NoError(t, err)
	require.Len(t, servers, 2)
	assert.Equal(t, problemUnreadable, servers[1].Problem)
	assert.Empty(t, servers[0].Problem)
}

// TestProblemOf covers why a server did not start as the list says it. Each
// known cause says what to do. Anything else points to the log. None shows
// error text.
func TestProblemOf(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		err  error
		want string
	}{
		"unreadable":  {fmt.Errorf("%w: r730xd: %w: eof", ErrInvalid, errUnreadable), problemUnreadable},
		"no vault":    {fmt.Errorf("%w: %w", ErrPassword, errNoVault), problemNoVault},
		"no seal key": {fmt.Errorf("%w: %w", ErrPassword, errNoSealKey), problemNoSealKey},
		"no template": {fmt.Errorf("%w: %w", config.ErrInvalidSetting, control.ErrUnknownTemplate), problemNoTemplate},
		"invalid":     {fmt.Errorf("%w: %w: privilege", ErrInvalid, config.ErrInvalidSetting), problemInvalid},
		"other":       {errBroken, problemOther},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, test.want, problemOf(test.err))
			assert.NotContains(t, problemOf(test.err), "inventory:")
		})
	}
}

// TestReadsFail covers a store that fails. Each read reports it.
func TestReadsFail(t *testing.T) {
	t.Parallel()

	database := mocks.NewMockStore(t)
	database.EXPECT().Server(mock.Anything, "r730xd").Return(store.Server{}, errBroken)
	database.EXPECT().Servers(mock.Anything).Return(nil, errBroken)

	log := &warnings{}
	service := New(Config{
		Store: database, Fleet: mocks.NewMockFleet(t), Keys: nil, Secrets: nil, Log: log, Now: time.Now,
		Passive: false,
	})

	_, err := service.Get(t.Context(), "r730xd")
	require.ErrorIs(t, err, errBroken)

	_, err = service.List(t.Context())
	require.ErrorIs(t, err, errBroken)

	require.ErrorIs(t, service.Load(t.Context()), errBroken)

	service.Sync(t.Context())
	assert.Equal(t, []string{"Reading the servers failed"}, log.logged())
}

// TestListAfterFailedRead covers a change whose list could not be read
// again. The failure is logged. The list then reads the store until the next
// change.
func TestListAfterFailedRead(t *testing.T) {
	t.Parallel()

	database := mocks.NewMockStore(t)
	database.EXPECT().CreateServer(mock.Anything, mock.Anything).Return(nil).Once()
	database.EXPECT().Audit(mock.Anything, mock.Anything).Return(nil).Once()
	database.EXPECT().Servers(mock.Anything).Return(nil, errBroken).Once()
	database.EXPECT().Servers(mock.Anything).Return([]store.Server{{Name: "r730xd", Settings: "{}"}}, nil).Twice()

	running := mocks.NewMockFleet(t)
	running.EXPECT().Add(mock.Anything).Return(nil).Once()
	running.EXPECT().Controller(mock.Anything).Return(nil, false).Maybe()

	log := &warnings{}
	service := New(Config{
		Store: database, Fleet: running, Keys: keyring(t, "a"), Secrets: nil, Log: log, Now: time.Now, Passive: false,
	})

	_, err := service.Create(t.Context(), admin, &Change{Password: "calvin", Settings: settings("r730xd")})
	require.NoError(t, err)
	assert.Equal(t, []string{"Reading the servers failed"}, log.logged())

	for range 2 {
		servers, listErr := service.List(t.Context())
		require.NoError(t, listErr)
		require.Len(t, servers, 1)
		assert.True(t, servers[0].Running)
	}
}

// TestLoadLeavesOutBrokenServers covers servers that cannot start. Each is
// logged. The others still start. A password no key opens stays as it is.
func TestLoadLeavesOutBrokenServers(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	add(t, f, "r720")
	add(t, f, "r730xd")

	f.service.cfg.Keys = keyring(t, "b")
	f.fleet.EXPECT().Add(mock.Anything).Return(errBroken).Once()
	f.fleet.EXPECT().Add(mock.Anything).Return(nil).Once()

	require.NoError(t, f.service.Load(t.Context()))
	assert.Equal(t, []string{
		"A password was not sealed again", "A server did not start", "A password was not sealed again",
	}, f.log.logged())
}
