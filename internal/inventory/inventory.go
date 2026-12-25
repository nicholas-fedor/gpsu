// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// Store keeps the servers and the audit log.
type Store interface {
	// CreateServer adds a server.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server.
	//
	// Returns:
	//   - error: [store.ErrServerExists], or a failed statement.
	CreateServer(ctx context.Context, server *store.Server) error

	// UpdateServer replaces a server's settings and password.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server.
	//
	// Returns:
	//   - error: [store.ErrNotFound], or a failed statement.
	UpdateServer(ctx context.Context, server *store.Server) error

	// DeleteServer removes a server.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the server's name.
	//
	// Returns:
	//   - error: [store.ErrNotFound], or a failed statement.
	DeleteServer(ctx context.Context, name string) error

	// Server returns one server.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the server's name.
	//
	// Returns:
	//   - store.Server: the server.
	//   - error: [store.ErrNotFound], or a failed query.
	Server(ctx context.Context, name string) (store.Server, error)

	// Servers returns every server sorted by name.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []store.Server: the servers.
	//   - error: a failed query.
	Servers(ctx context.Context) ([]store.Server, error)

	// Audit appends an event to the audit log.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - event: the event.
	//
	// Returns:
	//   - error: a failed insert.
	Audit(ctx context.Context, event store.Event) error
}

// Fleet runs a controller for each server.
type Fleet interface {
	// Add starts a server's controller.
	//
	// Parameters:
	//   - spec: the server.
	//
	// Returns:
	//   - error: a server the fleet refuses.
	Add(spec *fleet.Spec) error

	// Replace restarts a server's controller with a new configuration.
	//
	// Parameters:
	//   - spec: the server.
	//
	// Returns:
	//   - error: a server the fleet does not have or refuses.
	//     A [*fleet.HandoffError] says that the new controller runs, but the
	//     old one couldn't hand its fans back.
	Replace(spec *fleet.Spec) error

	// Remove stops a server's controller. It hands the fans back first.
	//
	// Parameters:
	//   - name: the server's name.
	//
	// Returns:
	//   - error: a server the fleet does not have, or a
	//     [*fleet.HandoffError] for one that left without handing its fans back.
	Remove(name string) error

	// Names returns every running server's name in order.
	//
	// Returns:
	//   - []string: the names.
	Names() []string

	// Controller returns a running server's controller.
	//
	// Parameters:
	//   - name: the server's name.
	//
	// Returns:
	//   - *control.Controller: the controller.
	//   - bool: false for a server the fleet does not run.
	Controller(name string) (*control.Controller, bool)

	// Session returns a running server's session with its BMC.
	//
	// Parameters:
	//   - name: the server's name.
	//
	// Returns:
	//   - control.Session: the session.
	//   - bool: false for a server the fleet does not run.
	Session(name string) (control.Session, bool)
}

// Secrets reads secrets from Vault at each login.
type Secrets interface {
	// Secret returns a credential for a key in Vault.
	//
	// Parameters:
	//   - ref: the key.
	//
	// Returns:
	//   - vault.Secret: the credential.
	Secret(ref vault.Ref) vault.Secret
}

// Config is what a [Service] needs.
type Config struct {
	// Store keeps the servers.
	Store Store

	// Fleet runs them.
	Fleet Fleet

	// Keys seal the passwords, or are nil without a seal key.
	Keys *seal.Keyring

	// Secrets reads passwords from Vault, or is nil without Vault.
	Secrets Secrets

	// Log records servers that cannot start.
	Log control.Logger

	// Now returns the current time.
	Now func() time.Time

	// Passive puts every server in passive mode whatever its own setting says.
	Passive bool
}

// Service keeps the servers gpsu controls.
type Service struct {
	// listed holds the stored servers as read after the last change, in name
	// order. It is nil before the first load and after a failed read. List
	// then reads the store.
	listed atomic.Pointer[[]listing]

	// started holds how each server's last start went. A server it lacks has
	// not started.
	started map[string]launch

	// cfg is the configuration.
	cfg Config

	// mu serializes changes. The store and the fleet then change in step.
	mu sync.Mutex

	// startedMu guards started.
	startedMu sync.Mutex
}

// listing is a stored server as the list keeps it.
type listing struct {
	// unreadable is why its stored settings don't read, or nil.
	unreadable error

	// server is what was read of it. Its state is not filled in.
	server Server
}

// launch is how a server's last start went.
type launch struct {
	// failure is why it did not start, or nil for a server that runs.
	failure error

	// row is the stored server it started from.
	row store.Server
}

// Server is a server as admins see it. It never holds a password.
type Server struct {
	// Created is when it was added.
	Created time.Time

	// Updated is when it last changed.
	Updated time.Time

	// PCIeCooling reports whether the iDRAC's cooling response to
	// third-party PCIe cards is on as the server's controller last read it.
	// It is nil before a read and for a server that does not run.
	PCIeCooling *bool

	// CreatedBy is who added it.
	CreatedBy string

	// UpdatedBy is who last changed it.
	UpdatedBy string

	// Problem says why the server did not start from its settings, or is "". A
	// server that runs all the same still uses its earlier settings.
	Problem string

	// Settings are its settings.
	Settings config.Server

	// Sealed reports a password sealed in the database. Otherwise the
	// password is named in Vault.
	Sealed bool

	// Running reports a server whose controller runs.
	Running bool
}

// Actor is who changes a server.
type Actor struct {
	// Subject is the user.
	Subject string

	// Role is their role.
	Role auth.Role
}

// Audit actions.
const (
	// ActionAdd is a server added.
	ActionAdd = "server-add"

	// ActionChange is a server changed.
	ActionChange = "server-change"

	// ActionRemove is a server removed.
	ActionRemove = "server-remove"
)

// keyServer is the log key of a server's name.
const keyServer = "server"

// Why a server did not start, as the list of servers says it. Each says
// what to do about it. The log keeps the full error.
const (
	// problemUnreadable is stored settings gpsu can't read.
	problemUnreadable = "Its stored settings don't read. Edit it to enter them again, or remove it."

	// problemNoVault is a password in Vault while Vault isn't set up.
	problemNoVault = "Its password is in Vault, and Vault isn't set up. Set GPSU_VAULT_ADDRESS, then restart gpsu."

	// problemNoSealKey is a password encrypted with the seal key while gpsu
	// has no seal key.
	problemNoSealKey = "Its password is encrypted with the seal key, and gpsu has no seal key. " +
		"Set GPSU_SEAL_KEY_FILE or GPSU_SEAL_KEY_VAULT, then restart gpsu."

	// problemNoTemplate is a template gpsu doesn't have.
	problemNoTemplate = "Its template doesn't exist. Edit it to choose another."

	// problemInvalid is settings that don't hold under this gpsu.
	problemInvalid = "Its settings aren't valid. Edit it and save to see what to fix."

	// problemOther is any other failure to start.
	problemOther = "Fan control didn't start. The log has the cause."

	// problemEarlier comes before the reason when the server still runs from the
	// settings it had before.
	problemEarlier = "Fan control still uses the earlier settings. "
)

// keyError is the log key of an error.
const keyError = "error"

// Errors.
var (
	// ErrForbidden reports a caller who is not an admin.
	ErrForbidden = errors.New("inventory: only an admin may change servers")

	// ErrUnknown reports a server gpsu does not have.
	ErrUnknown = errors.New("inventory: unknown server")

	// ErrExists reports a server whose name another server has.
	ErrExists = errors.New("inventory: a server with that name exists")

	// ErrInvalid reports settings gpsu cannot use.
	ErrInvalid = errors.New("inventory: invalid server")

	// ErrPassword reports a password missing, given twice, or with nowhere
	// to keep it.
	ErrPassword = errors.New("inventory: invalid password")

	// ErrNotRunning reports a server whose controller does not run.
	ErrNotRunning = errors.New("inventory: the server is not running")

	// ErrTest reports a test whose reads from the BMC failed.
	ErrTest = errors.New("inventory: the test could not read the BMC")

	// ErrNotHandedBack reports a server changed or removed whose fans the iDRAC
	// did not take back first. The change or the removal stands.
	ErrNotHandedBack = errors.New("inventory: the fans were not handed back")

	// errUnreadable reports stored settings that don't parse.
	errUnreadable = errors.New("the stored settings don't read")

	// errNoVault reports a password in Vault while Vault isn't set up.
	errNoVault = errors.New("the password is in Vault, and Vault isn't set up")

	// errNoSealKey reports a password encrypted with the seal key while gpsu
	// has no seal key.
	errNoSealKey = errors.New("the password is encrypted with the seal key, and gpsu has no seal key")
)

// New returns the service.
//
// Parameters:
//   - cfg: the service's configuration.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	return &Service{
		listed: atomic.Pointer[[]listing]{}, cfg: cfg, started: map[string]launch{}, mu: sync.Mutex{},
		startedMu: sync.Mutex{},
	}
}

// Get returns one server.
//
// Parameters:
//   - ctx: cancellation.
//   - name: the server's name.
//
// Returns:
//   - Server: the server.
//   - error: [ErrUnknown], or a failed query.
func (s *Service) Get(ctx context.Context, name string) (Server, error) {
	row, err := s.cfg.Store.Server(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return Server{}, refusal.Newf(ErrUnknown, "no server is named %s", name)
	}

	if err != nil {
		return Server{}, fmt.Errorf("inventory: %w", err)
	}

	read := listingOf(&row)

	return s.stateOf(&read), nil
}

// List returns every server sorted by name. It reads the servers the service
// keeps since the last change. It reads the store only before they first
// load or after a failed read. The servers share their settings' pointers
// with what the service keeps. Callers must not change what they reach.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []Server: the servers.
//   - error: a failed query.
func (s *Service) List(ctx context.Context) ([]Server, error) {
	listed := s.listed.Load()
	if listed == nil {
		rows, err := s.cfg.Store.Servers(ctx)
		if err != nil {
			return nil, fmt.Errorf("inventory: %w", err)
		}

		read := listingsOf(rows)

		listed = &read
	}

	servers := make([]Server, 0, len(*listed))

	for i := range *listed {
		servers = append(servers, s.stateOf(&(*listed)[i]))
	}

	return servers, nil
}

// Load starts every stored server. A password sealed under a previous key is
// sealed again under the current one. A server that cannot start is logged
// and left out. The others still start.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a failed query.
func (s *Service) Load(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.cfg.Store.Servers(ctx)
	if err != nil {
		return fmt.Errorf("inventory: %w", err)
	}

	defer s.keep(rows)

	for i := range rows {
		err = s.reseal(ctx, &rows[i])
		if err != nil {
			s.cfg.Log.Warn(ctx, "A password was not sealed again", keyServer, rows[i].Name, keyError, err)
		}

		s.warnStart(ctx, rows[i].Name, s.start(&rows[i]))
	}

	return nil
}

// SealKey names the key a new password is sealed under.
//
// Returns:
//   - string: the key's ID, or "" without a seal key.
func (s *Service) SealKey() string {
	if s.cfg.Keys == nil {
		return ""
	}

	return s.cfg.Keys.Current()
}

// keep makes stored servers what List shows.
//
// Parameters:
//   - rows: the stored servers in name order.
func (s *Service) keep(rows []store.Server) {
	read := listingsOf(rows)
	s.listed.Store(&read)
}

// noteStart notes how a server's start went.
//
// Parameters:
//   - row: the stored server it started from.
//   - err: the start's failure, or nil for a server that runs.
func (s *Service) noteStart(row *store.Server, err error) {
	s.startedMu.Lock()
	defer s.startedMu.Unlock()

	s.started[row.Name] = launch{failure: err, row: *row}
}

// relist reads the stored servers into what List shows. Each change calls it
// before it lets the next change start. A failed read is logged. List then
// reads the store until the next change.
//
// Parameters:
//   - ctx: the change's context. Its end does not stop the read.
func (s *Service) relist(ctx context.Context) {
	rows, err := s.cfg.Store.Servers(context.WithoutCancel(ctx))
	if err != nil {
		s.cfg.Log.Warn(ctx, "Reading the servers failed", keyError, err)
		s.listed.Store(nil)

		return
	}

	s.keep(rows)
}

// spec resolves a stored server into what the fleet runs. Its password
// resolves at each login.
//
// Parameters:
//   - row: the stored server.
//
// Returns:
//   - *fleet.Spec: the server.
//   - error: [ErrInvalid] for settings that do not resolve, or
//     [ErrPassword] for a password gpsu cannot reach.
func (s *Service) spec(row *store.Server) (*fleet.Spec, error) {
	server, err := serverOf(row)
	if err != nil {
		return nil, err
	}

	credential, err := s.credential(&server.Settings, row.Name)
	if err != nil {
		return nil, err
	}

	target, err := server.Settings.Resolve(credential, s.cfg.Passive)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	return &fleet.Spec{Session: target.Session, Control: target.Control}, nil
}

// start adds a stored server to the fleet. It notes how the start went.
//
// Parameters:
//   - row: the stored server.
//
// Returns:
//   - error: settings that do not resolve, or a server the fleet refuses.
func (s *Service) start(row *store.Server) error {
	spec, err := s.spec(row)
	if err == nil {
		err = s.cfg.Fleet.Add(spec)
		if err != nil {
			err = fmt.Errorf("inventory: %w", err)
		}
	}

	s.noteStart(row, err)

	return err
}

// stateOf adds whether a stored server runs to what was read of it. A server
// whose settings don't read says why.
//
// Parameters:
//   - read: the stored server as read.
//
// Returns:
//   - Server: the server.
func (s *Service) stateOf(read *listing) Server {
	server := read.server

	s.withState(&server)

	if read.unreadable != nil && server.Problem == "" {
		server.Problem = problemOf(read.unreadable)
	}

	return server
}

// stopped forgets how a server's start went once it no longer runs.
//
// Parameters:
//   - name: the server's name.
func (s *Service) stopped(name string) {
	s.startedMu.Lock()
	defer s.startedMu.Unlock()

	delete(s.started, name)
}

// unchanged reports a server that runs from the same stored server. It need
// not restart. Times compare to the millisecond the store keeps.
//
// Parameters:
//   - row: the stored server.
//
// Returns:
//   - bool: true for a server that runs from the same settings and password.
func (s *Service) unchanged(row *store.Server) bool {
	s.startedMu.Lock()
	defer s.startedMu.Unlock()

	last, ok := s.started[row.Name]

	return ok && last.failure == nil && last.row.Settings == row.Settings && last.row.KeyID == row.KeyID &&
		bytes.Equal(last.row.SealedPassword, row.SealedPassword) &&
		last.row.Updated.UnixMilli() == row.Updated.UnixMilli()
}

// warnStart logs what went wrong when a server started. A start without a
// problem logs nothing.
//
// Parameters:
//   - ctx: cancellation.
//   - name: the server's name.
//   - err: the start's failure, or nil.
func (s *Service) warnStart(ctx context.Context, name string, err error) {
	switch {
	case err == nil:
	case errors.Is(err, ErrNotHandedBack):
		s.cfg.Log.Warn(ctx, "A server restarted without handing its fans back first", keyServer, name, keyError, err)
	default:
		s.cfg.Log.Warn(ctx, "A server did not start", keyServer, name, keyError, err)
	}
}

// withState adds whether a server runs to what was read of it. It also adds
// why it did not start. A running server also gets its PCIe cooling
// response.
//
// Parameters:
//   - server: the server read. Its state is filled in.
func (s *Service) withState(server *Server) {
	s.startedMu.Lock()
	defer s.startedMu.Unlock()

	last, ok := s.started[server.Settings.Name]

	controller, running := s.cfg.Fleet.Controller(server.Settings.Name)

	// The fleet has no controller for a moment while a server restarts. It counts
	// as running then too.
	server.Running = running || (ok && last.failure == nil)

	if last.failure != nil {
		server.Problem = problemOf(last.failure)
	}

	if !running {
		return
	}

	server.PCIeCooling = controller.PCIeCooling()

	if server.Problem != "" {
		server.Problem = problemEarlier + server.Problem
	}
}

// listingOf reads a stored server for the list. A server whose settings don't
// read still shows by its name. An admin can then see it and fix or remove
// it.
//
// Parameters:
//   - row: the stored server.
//
// Returns:
//   - listing: the server as read.
func listingOf(row *store.Server) listing {
	server, err := serverOf(row)
	if err != nil {
		var named config.Server

		named.Name = row.Name
		server = Server{
			Created: row.Created, Updated: row.Updated, CreatedBy: row.CreatedBy, UpdatedBy: row.UpdatedBy,
			Settings: named, Problem: "", Sealed: row.SealedPassword != nil, Running: false, PCIeCooling: nil,
		}
	}

	return listing{unreadable: err, server: server}
}

// listingsOf reads stored servers for the list in their order.
//
// Parameters:
//   - rows: the stored servers.
//
// Returns:
//   - []listing: the servers as read.
func listingsOf(rows []store.Server) []listing {
	read := make([]listing, 0, len(rows))

	for i := range rows {
		read = append(read, listingOf(&rows[i]))
	}

	return read
}

// problemOf says why a server did not start in words the list of servers
// shows.
//
// Parameters:
//   - err: the start's failure.
//
// Returns:
//   - string: what went wrong and what to do about it.
func problemOf(err error) string {
	switch {
	case errors.Is(err, errUnreadable):
		return problemUnreadable
	case errors.Is(err, errNoVault):
		return problemNoVault
	case errors.Is(err, errNoSealKey):
		return problemNoSealKey
	case errors.Is(err, control.ErrUnknownTemplate):
		return problemNoTemplate
	case errors.Is(err, config.ErrInvalidSetting):
		return problemInvalid
	default:
		return problemOther
	}
}

// serverOf reads a stored server.
//
// Parameters:
//   - row: the stored server.
//
// Returns:
//   - Server: the server.
//   - error: [ErrInvalid] for settings that do not parse.
func serverOf(row *store.Server) (Server, error) {
	var settings config.Server

	// A key gpsu doesn't know fails the read. Dropping it could change how
	// the server runs, such as a passive server starting in active mode.
	decoder := json.NewDecoder(strings.NewReader(row.Settings))
	decoder.DisallowUnknownFields()

	err := decoder.Decode(&settings)
	if err != nil {
		return Server{}, fmt.Errorf("%w: %s: %w: %w", ErrInvalid, row.Name, errUnreadable, err)
	}

	settings.Name = row.Name

	return Server{
		Created: row.Created, Updated: row.Updated, CreatedBy: row.CreatedBy, UpdatedBy: row.UpdatedBy,
		Settings: settings, Problem: "", Sealed: row.SealedPassword != nil, Running: false, PCIeCooling: nil,
	}, nil
}
