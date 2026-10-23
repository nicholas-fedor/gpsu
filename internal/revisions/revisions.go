// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package revisions

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Applier runs curves on the servers' controllers.
type Applier interface {
	// SetCurve replaces a server's curve. The change takes effect at its next
	// tick.
	//
	// Parameters:
	//   - server: the server's name.
	//   - replacement: the curve, or nil for the configured one.
	//
	// Returns:
	//   - error: [control.ErrCurve] for a curve the policy cannot run.
	SetCurve(server string, replacement curve.Curve) error
}

// Servers says which servers there are and the curve each was configured
// with.
type Servers interface {
	// Configured returns a server's configured curve.
	//
	// Parameters:
	//   - server: the server's name.
	//
	// Returns:
	//   - curve.Curve: the curve.
	//   - bool: false for an unknown server.
	Configured(server string) (curve.Curve, bool)

	// Names returns every server's name.
	//
	// Returns:
	//   - []string: the names.
	Names() []string
}

// Config is what a [Service] needs.
type Config struct {
	// Store keeps the revisions, the states, and the audit log.
	Store *store.Store

	// Apply runs curves on the controllers.
	Apply Applier

	// Servers says which servers there are and their configured curves.
	Servers Servers

	// Now returns the current time.
	Now func() time.Time

	// Log records curves that could not be applied.
	Log control.Logger
}

// Actor is who changes a curve.
type Actor struct {
	// Subject is the user.
	Subject string

	// Role is their role.
	Role auth.Role
}

// View is a server's curve and its history.
type View struct {
	// Active is the curve the server runs.
	Active curve.Curve

	// Configured is the curve in the configuration file.
	Configured curve.Curve

	// Revisions are the newest revisions in order from the newest.
	Revisions []store.Revision
	// State is which revision runs and how the curve may change.
	State store.CurveState
}

// Service changes which curve each server runs.
type Service struct {
	// cfg is the configuration.
	cfg Config
}

// Audit actions of curves.
const (
	// ActionSave records a new revision.
	ActionSave = "curve-save"

	// ActionRollback records running an earlier revision or the configured
	// curve.
	ActionRollback = "curve-rollback"

	// ActionPin records a curve pinned.
	ActionPin = "curve-pin"

	// ActionUnpin records a curve unpinned.
	ActionUnpin = "curve-unpin"

	// ActionLearn records learning turned on for a server.
	ActionLearn = "curve-learn"

	// ActionUnlearn records learning turned off for a server.
	ActionUnlearn = "curve-unlearn"

	// ActionLearned records a revision learning made.
	ActionLearned = "curve-learned"
)

// historyLimit is how many revisions a view holds.
const historyLimit = 50

// Log keys.
const (
	keyServer = "server"
	keyError  = "error"
)

// Errors.
var (
	// ErrUnknownServer reports a server gpsu does not control.
	ErrUnknownServer = errors.New("revisions: unknown server")

	// ErrForbidden reports a change only an admin may make.
	ErrForbidden = errors.New("revisions: only an admin may change a curve")

	// ErrInvalid reports a curve the server's policy cannot run.
	ErrInvalid = errors.New("revisions: invalid curve")

	// ErrNotFound reports a revision the server does not have.
	ErrNotFound = errors.New("revisions: no such revision")
)

// New returns a service.
//
// Parameters:
//   - cfg: what the service uses.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	return &Service{cfg: cfg}
}

// Apply runs each server's chosen revision. The daemon calls it when it
// starts. [Service.Forget] calls it after a restore. A revision that cannot be read or run is logged. Its server keeps
// the curve it runs.
//
// Parameters:
//   - ctx: cancellation.
func (s *Service) Apply(ctx context.Context) {
	for _, server := range s.cfg.Servers.Names() {
		s.ApplyTo(ctx, server)
	}
}

// ApplyTo runs one server's chosen revision. A server that joins while gpsu
// runs gets its curve this way. A revision that cannot be read or run is
// logged. The server keeps the curve it runs.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
func (s *Service) ApplyTo(ctx context.Context, server string) {
	err := s.applyState(ctx, server)
	if err != nil {
		s.cfg.Log.Warn(ctx, "Running a server's chosen curve failed", keyServer, server, keyError, err)
	}
}

// Forget runs each server's chosen revision again. A restore that replaces
// the stored curves calls it.
func (s *Service) Forget() {
	s.Apply(context.Background())
}

// Get returns a server's curve and its history.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
//
// Returns:
//   - View: the curve and its history.
//   - error: [ErrUnknownServer], or a failed query.
func (s *Service) Get(ctx context.Context, server string) (View, error) {
	configured, ok := s.cfg.Servers.Configured(server)
	if !ok {
		return View{}, ErrUnknownServer
	}

	state, err := s.cfg.Store.CurveState(ctx, server)
	if err != nil {
		return View{}, fmt.Errorf("revisions: %w", err)
	}

	revisions, err := s.cfg.Store.Revisions(ctx, server, historyLimit)
	if err != nil {
		return View{}, fmt.Errorf("revisions: %w", err)
	}

	view := View{State: state, Active: configured, Configured: configured, Revisions: revisions}

	if state.RevisionID != 0 {
		running, err := s.cfg.Store.Revision(ctx, state.RevisionID)
		if err != nil {
			return View{}, fmt.Errorf("revisions: %w", err)
		}

		view.Active = running.Curve
	}

	return view, nil
}

// Learn lets gpsu propose revisions from a server's readings. A pinned curve
// still stays as it is.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - server: the server's name.
//
// Returns:
//   - error: [ErrForbidden], [ErrUnknownServer], or a failed statement.
func (s *Service) Learn(ctx context.Context, actor Actor, server string) error {
	return s.change(ctx, actor, server, ActionLearn, func(state *store.CurveState) { state.Learning = true })
}

// Learned stores a revision learning proposed and runs it. It reads the
// server's state again first. It does nothing when learning is off or the
// curve is pinned by then. A change racing the proposal therefore wins.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
//   - proposed: the proposed curve.
//   - reason: what learning found.
//
// Returns:
//   - store.Revision: the revision.
//   - bool: false when nothing was stored.
//   - error: [ErrUnknownServer], [ErrInvalid], or a failed statement.
func (s *Service) Learned(
	ctx context.Context, server string, proposed curve.Curve, reason string,
) (store.Revision, bool, error) {
	if _, ok := s.cfg.Servers.Configured(server); !ok {
		return store.Revision{}, false, ErrUnknownServer
	}

	state, err := s.cfg.Store.CurveState(ctx, server)
	if err != nil {
		return store.Revision{}, false, fmt.Errorf("revisions: %w", err)
	}

	if !state.Learning || state.Pinned {
		return store.Revision{}, false, nil
	}

	revision, err := s.commit(ctx, &state, proposed, store.ActorDaemon, reason, ActionLearned)
	if err != nil {
		return store.Revision{}, false, err
	}

	return revision, true, nil
}

// Pin keeps a server's curve as it is. Learning then proposes nothing for it.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - server: the server's name.
//
// Returns:
//   - error: [ErrForbidden], [ErrUnknownServer], or a failed statement.
func (s *Service) Pin(ctx context.Context, actor Actor, server string) error {
	return s.change(ctx, actor, server, ActionPin, func(state *store.CurveState) { state.Pinned = true })
}

// Rollback runs an earlier revision of a server's curve or its configured
// curve.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - server: the server's name.
//   - revisionID: the revision, or 0 for the configured curve.
//
// Returns:
//   - error: [ErrForbidden], [ErrUnknownServer], [ErrNotFound],
//     [ErrInvalid], or a failed statement.
func (s *Service) Rollback(ctx context.Context, actor Actor, server string, revisionID int64) error {
	state, err := s.stateFor(ctx, actor, server)
	if err != nil {
		return err
	}

	var replacement curve.Curve

	if revisionID != 0 {
		revision, readErr := s.cfg.Store.Revision(ctx, revisionID)
		if errors.Is(readErr, store.ErrNotFound) || (readErr == nil && revision.Server != server) {
			return ErrNotFound
		}

		if readErr != nil {
			return fmt.Errorf("revisions: %w", readErr)
		}

		replacement = revision.Curve
	}

	err = s.run(ctx, &state, replacement, revisionID, actor.Subject)
	if err != nil {
		return err
	}

	s.audit(ctx, actor.Subject, ActionRollback, server, revisionLabel(revisionID))

	return nil
}

// Save stores a new revision of a server's curve and runs it.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - server: the server's name.
//   - replacement: the curve.
//   - reason: why it changes.
//
// Returns:
//   - store.Revision: the revision.
//   - error: [ErrForbidden], [ErrUnknownServer], [ErrInvalid], or a failed
//     statement.
func (s *Service) Save(
	ctx context.Context, actor Actor, server string, replacement curve.Curve, reason string,
) (store.Revision, error) {
	state, err := s.stateFor(ctx, actor, server)
	if err != nil {
		return store.Revision{}, err
	}

	return s.commit(ctx, &state, replacement, actor.Subject, reason, ActionSave)
}

// Unlearn stops gpsu from proposing revisions for a server.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - server: the server's name.
//
// Returns:
//   - error: [ErrForbidden], [ErrUnknownServer], or a failed statement.
func (s *Service) Unlearn(ctx context.Context, actor Actor, server string) error {
	return s.change(ctx, actor, server, ActionUnlearn, func(state *store.CurveState) { state.Learning = false })
}

// Unpin lets learning propose revisions for a server again.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - server: the server's name.
//
// Returns:
//   - error: [ErrForbidden], [ErrUnknownServer], or a failed statement.
func (s *Service) Unpin(ctx context.Context, actor Actor, server string) error {
	return s.change(ctx, actor, server, ActionUnpin, func(state *store.CurveState) { state.Pinned = false })
}

// applyState runs a server's stored revision or its configured curve.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
//
// Returns:
//   - error: a failed query, or a revision the controller refuses.
func (s *Service) applyState(ctx context.Context, server string) error {
	state, err := s.cfg.Store.CurveState(ctx, server)
	if err != nil {
		return fmt.Errorf("revisions: %w", err)
	}

	replacement, err := s.chosen(ctx, &state)
	if err != nil {
		return err
	}

	err = s.cfg.Apply.SetCurve(server, replacement)
	if err != nil {
		return fmt.Errorf("revisions: %w", err)
	}

	return nil
}

// audit records a change. It logs a failure to record it.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - action: what happened.
//   - server: the server.
//   - detail: the change.
func (s *Service) audit(ctx context.Context, actor, action, server, detail string) {
	err := s.cfg.Store.Audit(ctx, store.Event{
		Time: s.cfg.Now(), ID: 0, Actor: actor, Action: action, Server: server, Detail: detail,
	})
	if err != nil {
		s.cfg.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
}

// change changes how a server's curve may change and records it.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - server: the server's name.
//   - action: the audit action.
//   - apply: changes the state.
//
// Returns:
//   - error: [ErrForbidden], [ErrUnknownServer], or a failed statement.
func (s *Service) change(
	ctx context.Context, actor Actor, server, action string, apply func(state *store.CurveState),
) error {
	state, err := s.stateFor(ctx, actor, server)
	if err != nil {
		return err
	}

	apply(&state)

	state.Updated, state.UpdatedBy = s.cfg.Now(), actor.Subject

	err = s.cfg.Store.SetCurveState(ctx, &state)
	if err != nil {
		return fmt.Errorf("revisions: %w", err)
	}

	s.audit(ctx, actor.Subject, action, server, "")

	return nil
}

// chosen returns the curve a state chooses.
//
// Parameters:
//   - ctx: cancellation.
//   - state: the state.
//
// Returns:
//   - curve.Curve: the revision's curve, or nil for the configured one.
//   - error: a failed query.
func (s *Service) chosen(ctx context.Context, state *store.CurveState) (curve.Curve, error) {
	if state.RevisionID == 0 {
		return nil, nil
	}

	revision, err := s.cfg.Store.Revision(ctx, state.RevisionID)
	if err != nil {
		return nil, fmt.Errorf("revisions: %w", err)
	}

	return revision.Curve, nil
}

// commit runs a new revision on the server's controller. It then stores it
// as the one the server runs. A curve the controller refuses changes
// nothing. When storing fails, the server runs its previous curve again.
//
// Parameters:
//   - ctx: cancellation.
//   - state: the server's state to update.
//   - replacement: the curve.
//   - author: who made it.
//   - reason: why.
//   - action: the audit action.
//
// Returns:
//   - store.Revision: the revision.
//   - error: [ErrInvalid], or a failed statement.
func (s *Service) commit(
	ctx context.Context, state *store.CurveState, replacement curve.Curve, author, reason, action string,
) (store.Revision, error) {
	previous, err := s.chosen(ctx, state)
	if err != nil {
		return store.Revision{}, err
	}

	err = s.cfg.Apply.SetCurve(state.Server, replacement)
	if err != nil {
		return store.Revision{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	revision := store.Revision{
		Created: s.cfg.Now(), Server: state.Server, Author: author, Reason: reason, Curve: replacement, ID: 0,
	}

	err = s.cfg.Store.AddRevision(ctx, &revision)
	if err == nil {
		state.RevisionID, state.Updated, state.UpdatedBy = revision.ID, revision.Created, author
		err = s.cfg.Store.SetCurveState(ctx, state)
	}

	if err != nil {
		return store.Revision{}, errors.Join(fmt.Errorf("revisions: %w", err),
			s.cfg.Apply.SetCurve(state.Server, previous))
	}

	s.audit(ctx, author, action, state.Server, revisionLabel(revision.ID)+": "+reason)

	return revision, nil
}

// run applies a curve to the server's controller and records it as the one
// it runs. A curve the controller refuses changes nothing.
//
// Parameters:
//   - ctx: cancellation.
//   - state: the server's state to update.
//   - replacement: the curve, or nil for the configured one.
//   - revisionID: the revision, or 0 for the configured curve.
//   - actor: the admin.
//
// Returns:
//   - error: [ErrInvalid], or a failed statement. After a failed statement,
//     the server runs its previous curve again.
func (s *Service) run(
	ctx context.Context, state *store.CurveState, replacement curve.Curve, revisionID int64, actor string,
) error {
	previous, err := s.chosen(ctx, state)
	if err != nil {
		return err
	}

	err = s.cfg.Apply.SetCurve(state.Server, replacement)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	state.RevisionID, state.Updated, state.UpdatedBy = revisionID, s.cfg.Now(), actor

	err = s.cfg.Store.SetCurveState(ctx, state)
	if err != nil {
		return errors.Join(fmt.Errorf("revisions: %w", err), s.cfg.Apply.SetCurve(state.Server, previous))
	}

	return nil
}

// stateFor checks that an actor may change a server's curve and reads its
// state.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who would change it.
//   - server: the server's name.
//
// Returns:
//   - store.CurveState: the state.
//   - error: [ErrForbidden], [ErrUnknownServer], or a failed query.
func (s *Service) stateFor(ctx context.Context, actor Actor, server string) (store.CurveState, error) {
	if !actor.Role.Allows(auth.RoleAdmin) {
		return store.CurveState{}, ErrForbidden
	}

	if _, ok := s.cfg.Servers.Configured(server); !ok {
		return store.CurveState{}, ErrUnknownServer
	}

	state, err := s.cfg.Store.CurveState(ctx, server)
	if err != nil {
		return store.CurveState{}, fmt.Errorf("revisions: %w", err)
	}

	return state, nil
}

// revisionLabel names a revision for the audit log.
//
// Parameters:
//   - id: the revision, or 0 for the configured curve.
//
// Returns:
//   - string: the name such as "revision 12".
func revisionLabel(id int64) string {
	if id == 0 {
		return "the configured curve"
	}

	return "revision " + strconv.FormatInt(id, 10)
}
