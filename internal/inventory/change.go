// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/diagnosis"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Change is what an admin sends to add or change a server.
type Change struct {
	// Password is a typed password. It is "" for a password in Vault. A
	// change without one keeps the password sealed before.
	Password secret.Secret

	// Settings are the server's settings. A change keeps the server's name.
	Settings config.Server
}

// passwordField names the password among the changed settings.
const passwordField = "password"

// Create adds a server and starts its controller.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - change: the server.
//
// Returns:
//   - Server: the server added.
//   - error: [ErrForbidden], [ErrInvalid], [ErrPassword], [ErrExists], or a
//     failed statement.
func (s *Service) Create(ctx context.Context, actor Actor, change *Change) (Server, error) {
	if !actor.Role.Allows(auth.RoleAdmin) {
		return Server{}, ErrForbidden
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.relist(ctx)

	row, err := s.rowOf(&change.Settings, change.Password, nil, actor)
	if err != nil {
		return Server{}, err
	}

	err = s.cfg.Store.CreateServer(ctx, row)
	if errors.Is(err, store.ErrServerExists) {
		return Server{}, refusal.Newf(ErrExists, "a server named %s exists. Choose another name", row.Name)
	}

	if err != nil {
		return Server{}, fmt.Errorf("inventory: %w", err)
	}

	err = s.start(row)
	if err != nil {
		s.stopped(row.Name)

		return Server{}, errors.Join(err, s.cfg.Store.DeleteServer(ctx, row.Name))
	}

	detail := "Added at " + change.Settings.Host + " on the " + change.Settings.Template + " template"
	s.audit(ctx, actor, ActionAdd, row.Name, detail)

	read := listingOf(row)

	return s.stateOf(&read), nil
}

// Delete stops a server's controller and removes the server. The controller
// hands the fans back first. The server is removed even when that fails.
// Its readings stay until they age out. Its curve revisions stay in the
// database.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - name: the server's name.
//
// Returns:
//   - error: [ErrForbidden], [ErrUnknown], a failed statement, or
//     [ErrNotHandedBack].
func (s *Service) Delete(ctx context.Context, actor Actor, name string) error {
	if !actor.Role.Allows(auth.RoleAdmin) {
		return ErrForbidden
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.relist(ctx)

	_, err := s.Get(ctx, name)
	if err != nil {
		return err
	}

	released := s.cfg.Fleet.Remove(name)

	err = s.cfg.Store.DeleteServer(ctx, name)
	if err != nil {
		return fmt.Errorf("inventory: %w", err)
	}

	s.stopped(name)

	failure, next, failed := handoffFailure(released)
	if !failed {
		s.audit(ctx, actor, ActionRemove, name, "Removed")

		return nil
	}

	s.audit(ctx, actor, ActionRemove, name, "Removed, but "+failure)
	s.cfg.Log.Warn(ctx, "A server was removed without handing its fans back first", keyServer, name,
		keyError, released)

	return refusal.Wrap(ErrNotHandedBack, failure+". "+next, released)
}

// Forget makes the fleet run what the store holds. A restore that replaces
// the stored servers calls it.
func (s *Service) Forget() {
	s.Sync(context.Background())
}

// Sync makes the fleet run what the store holds. It stops servers the store
// no longer has. It restarts those whose stored settings or password changed.
// One that runs from the same stored server keeps running. Its fans then stay
// with gpsu. A server that cannot start is logged and left out.
//
// Parameters:
//   - ctx: cancellation.
func (s *Service) Sync(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.cfg.Store.Servers(ctx)
	if err != nil {
		s.cfg.Log.Warn(ctx, "Reading the servers failed", keyError, err)
		s.listed.Store(nil)

		return
	}

	defer s.keep(rows)

	stored := make(map[string]*store.Server, len(rows))
	for i := range rows {
		stored[rows[i].Name] = &rows[i]
	}

	for _, name := range s.cfg.Fleet.Names() {
		if _, ok := stored[name]; !ok {
			err = s.cfg.Fleet.Remove(name)
			if err != nil {
				s.cfg.Log.Warn(ctx, "Stopping a server failed", keyServer, name, keyError, err)
			}

			s.stopped(name)
		}
	}

	running := s.cfg.Fleet.Names()

	for _, name := range slices.Sorted(maps.Keys(stored)) {
		if slices.Contains(running, name) && s.unchanged(stored[name]) {
			continue
		}

		s.warnStart(ctx, name, s.restart(stored[name]))
	}
}

// Update changes a server's settings and restarts its controller. The old
// controller hands its fans back first. The change stands even when that
// fails, because the new controller already runs. Settings the controller would
// refuse change nothing.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - name: the server's name.
//   - change: the new settings. Their name must be "" or the server's.
//
// Returns:
//   - Server: the server changed.
//   - error: [ErrForbidden], [ErrUnknown], [ErrInvalid], [ErrPassword], a
//     failed statement, or [ErrNotHandedBack].
func (s *Service) Update(ctx context.Context, actor Actor, name string, change *Change) (Server, error) {
	if !actor.Role.Allows(auth.RoleAdmin) {
		return Server{}, ErrForbidden
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.relist(ctx)

	if change.Settings.Name != "" && change.Settings.Name != name {
		return Server{}, refusal.Newf(ErrInvalid, "a server's name stays as it was added")
	}

	existing, err := s.cfg.Store.Server(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return Server{}, refusal.Newf(ErrUnknown, "no server is named %s", name)
	}

	if err != nil {
		return Server{}, fmt.Errorf("inventory: %w", err)
	}

	change.Settings.Name = name

	row, err := s.rowOf(&change.Settings, change.Password, &existing, actor)
	if err != nil {
		return Server{}, err
	}

	err = s.apply(ctx, actor, &existing, row, change.Password)
	if err != nil {
		return Server{}, err
	}

	read := listingOf(row)

	return s.stateOf(&read), nil
}

// apply stores a changed server, restarts it, and records the change. A server
// that doesn't start gets its stored settings back.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - existing: the stored server before the change.
//   - row: the stored server after it.
//   - password: the typed password, or "".
//
// Returns:
//   - error: a failed statement, a server the fleet refuses, or
//     [ErrNotHandedBack] for a change that stands.
func (s *Service) apply(
	ctx context.Context, actor Actor, existing, row *store.Server, password secret.Secret,
) error {
	err := s.cfg.Store.UpdateServer(ctx, row)
	if err != nil {
		return fmt.Errorf("inventory: %w", err)
	}

	err = s.restart(row)
	if err != nil && !errors.Is(err, ErrNotHandedBack) {
		return errors.Join(err, s.cfg.Store.UpdateServer(ctx, existing))
	}

	detail := "Changed " + strings.Join(changed(existing, row, password), ", ")
	if failure, _, failed := handoffFailure(err); failed {
		detail += ", but " + failure

		s.warnStart(ctx, row.Name, err)
	}

	s.audit(ctx, actor, ActionChange, row.Name, detail)

	return err
}

// audit records a change. A failure to record it is logged.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who changed it.
//   - action: what changed.
//   - name: the server's name.
//   - detail: what the change was. It never holds a password.
func (s *Service) audit(ctx context.Context, actor Actor, action, name, detail string) {
	err := s.cfg.Store.Audit(ctx, store.Event{
		Time: s.cfg.Now(), Actor: actor.Subject, Action: action, Server: name, Detail: detail, ID: 0,
	})
	if err != nil {
		s.cfg.Log.Warn(ctx, "Writing the audit log failed", keyServer, name, keyError, err)
	}
}

// restart starts a stored server or restarts it with its stored settings.
//
// Parameters:
//   - row: the stored server.
//
// Returns:
//   - error: settings that do not resolve, or a server the fleet refuses.
//     [ErrNotHandedBack] is a server that runs from its stored settings after
//     its old controller couldn't hand the fans back.
func (s *Service) restart(row *store.Server) error {
	if !slices.Contains(s.cfg.Fleet.Names(), row.Name) {
		return s.start(row)
	}

	spec, err := s.spec(row)
	if err != nil {
		s.noteStart(row, err)

		return err
	}

	// The fleet has no controller while the old one hands its fans back. This note
	// keeps the server counted as running then.
	s.noteStart(row, nil)

	err = s.cfg.Fleet.Replace(spec)
	if failure, next, failed := handoffFailure(err); failed {
		return refusal.Wrap(ErrNotHandedBack, "the settings were saved, but "+failure+". "+next, err)
	}

	if err != nil {
		err = fmt.Errorf("inventory: %w", err)
		s.noteStart(row, err)
	}

	return err
}

// rowOf validates new settings and builds the stored server. Its password is
// sealed or named in Vault. The settings must hold without --passive. A
// stored server then still starts when gpsu runs without it.
//
// Parameters:
//   - settings: the settings.
//   - password: the typed password, or "".
//   - existing: the stored server, or nil for a new one.
//   - actor: who changes it.
//
// Returns:
//   - *store.Server: the stored server.
//   - error: [ErrInvalid] or [ErrPassword].
func (s *Service) rowOf(
	settings *config.Server, password secret.Secret, existing *store.Server, actor Actor,
) (*store.Server, error) {
	_, err := settings.Resolve(password, false)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	keyID, sealed, err := s.passwordOf(settings, password, existing)
	if err != nil {
		return nil, err
	}

	document, err := json.Marshal(settings)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	now := s.cfg.Now()
	row := &store.Server{
		Created: now, Updated: now, Name: settings.Name, Settings: string(document), KeyID: keyID,
		CreatedBy: actor.Subject, UpdatedBy: actor.Subject, SealedPassword: sealed,
	}

	if existing != nil {
		row.Created, row.CreatedBy = existing.Created, existing.CreatedBy
	}

	return row, nil
}

// changed names the settings a change altered for the audit log. A new
// password counts as a change. The password itself never shows.
//
// Parameters:
//   - before: the stored server before the change.
//   - after: the stored server after it.
//   - password: the typed password, or "".
//
// Returns:
//   - []string: the changed settings in order, or "nothing" for none.
func changed(before, after *store.Server, password secret.Secret) []string {
	old, updated := fields(before.Settings), fields(after.Settings)
	names := map[string]bool{}

	for key, value := range updated {
		if !reflect.DeepEqual(old[key], value) {
			names[key] = true
		}
	}

	for key := range old {
		if _, ok := updated[key]; !ok {
			names[key] = true
		}
	}

	if password != "" || (before.SealedPassword == nil) != (after.SealedPassword == nil) {
		names[passwordField] = true
	}

	if len(names) == 0 {
		return []string{"nothing"}
	}

	return slices.Sorted(maps.Keys(names))
}

// handoffFailure names the iDRAC that didn't take its fans back. The stored
// server doesn't hold that address after a removal or a change of address. The
// message and the audit log therefore both say it.
//
// Parameters:
//   - err: the change's or removal's failure, or nil.
//
// Returns:
//   - failure: the clause such as "the iDRAC at idrac.example didn't take its
//     fans back".
//   - next: why it didn't, what to check, and what gpsu does about it. gpsu has
//     no login after a restart for an iDRAC that its server doesn't use now.
//   - failed: false for any other outcome.
//
//nolint:nonamedreturns // Same-type returns need names.
func handoffFailure(err error) (failure, next string, failed bool) {
	due, ok := errors.AsType[*fleet.HandoffError](err)
	if !ok {
		return "", "", false
	}

	problem, fix := diagnosis.IDRAC(due.Err)

	next = strings.TrimSpace(problem+" "+fix) + " gpsu keeps trying until the iDRAC takes the fans"
	if !due.InUse() {
		next += " or gpsu stops. You can also run gpsu handoff against it. Use its new address if it has one"
	}

	return "the iDRAC at " + due.Address + " didn't take its fans back", next, true
}

// fields reads stored settings as a map for comparing.
//
// Parameters:
//   - document: the settings as JSON.
//
// Returns:
//   - map[string]any: the settings by key. It is empty for settings that do
//     not parse.
func fields(document string) map[string]any {
	var values map[string]any

	err := json.Unmarshal([]byte(document), &values)
	if err != nil {
		return map[string]any{}
	}

	return values
}
