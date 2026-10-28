// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overrides

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Book keeps the servers' overrides and applies them to the controllers.
type Book interface {
	// Clear ends a server's override.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: a failure to store the change.
	Clear(ctx context.Context, server string) error

	// Get returns a server's active override.
	//
	// Parameters:
	//   - server: the server's name.
	//
	// Returns:
	//   - *control.Override: the override, or nil for none.
	Get(server string) *control.Override

	// Set replaces a server's override.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server's name.
	//   - override: the override.
	//
	// Returns:
	//   - error: [control.ErrOverride], or a failure to store it.
	Set(ctx context.Context, server string, override *control.Override) error
}

// Auditor appends to the audit log.
type Auditor interface {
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

// Bounds says how long an override may last.
type Bounds interface {
	// Overrides returns the override choices that apply now.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - defaults.Overrides: the choices such as the longest override.
	//   - error: a failed query.
	Overrides(ctx context.Context) (defaults.Overrides, error)
}

// Config is what a [Service] needs.
type Config struct {
	// Book keeps the overrides.
	Book Book

	// Bounds says how long an override may last.
	Bounds Bounds

	// Audit records every change.
	Audit Auditor

	// Log records failures to write the audit log.
	Log control.Logger

	// Now returns the current time.
	Now func() time.Time
}

// Actor is who sets or clears an override and what their role may do.
type Actor struct {
	// Access is what their role may do.
	Access access.Policy

	// Subject is the user.
	Subject string

	// Role is their role.
	Role auth.Role
}

// Request asks for an override.
type Request struct {
	// Kind is a fixed speed or a hand-off to the iDRAC.
	Kind control.OverrideKind

	// Duration is how long it lasts.
	Duration time.Duration

	// Percent is the fixed speed.
	Percent float64
}

// Service sets and clears overrides.
type Service struct {
	// cfg is the configuration.
	cfg Config
}

// Audit actions of overrides.
const (
	// ActionSet records an override set.
	ActionSet = "override-set"

	// ActionClear records an override ended early.
	ActionClear = "override-clear"
)

// keyError is the log key of an error.
const keyError = "error"

// Errors.
var (
	// ErrInvalid reports an override that cannot be applied.
	ErrInvalid = errors.New("overrides: invalid override")

	// ErrForbidden reports an override the actor's role may not set.
	ErrForbidden = errors.New("overrides: not allowed for this role")
)

// New returns a service.
//
// Parameters:
//   - cfg: the book and its bounds, the audit log, the logger, and the clock.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	return &Service{cfg: cfg}
}

// Clear ends a server's override early.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who ends it.
//   - server: the server's name.
//
// Returns:
//   - error: [ErrForbidden] for a role below operator, or a failure to store
//     the change.
func (s *Service) Clear(ctx context.Context, actor Actor, server string) error {
	if !actor.Role.Allows(auth.RoleOperator) {
		return ErrForbidden
	}

	err := s.cfg.Book.Clear(ctx, server)
	if err != nil {
		return fmt.Errorf("overrides: %w", err)
	}

	s.audit(ctx, actor.Subject, ActionClear, server, "")

	return nil
}

// Get returns a server's active override.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - *control.Override: the override, or nil for none.
func (s *Service) Get(server string) *control.Override {
	return s.cfg.Book.Get(server)
}

// HandAll hands every server to the iDRAC for as long as the defaults say.
// A server that cannot be handed off does not stop the others. The iDRAC is
// the safe side.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who hands them off.
//   - servers: the servers' names.
//
// Returns:
//   - error: [ErrForbidden] for a role that may not hand off, a failure to
//     read the bounds, or the servers that could not be handed off.
func (s *Service) HandAll(ctx context.Context, actor Actor, servers []string) error {
	if !actor.Access.Can(access.HandToIDRAC) {
		return ErrForbidden
	}

	bounds, err := s.cfg.Bounds.Overrides(ctx)
	if err != nil {
		return fmt.Errorf("overrides: %w", err)
	}

	request := Request{Kind: control.OverrideAuto, Duration: bounds.HandAll, Percent: 0}
	failures := make([]error, 0, len(servers))

	for _, server := range servers {
		_, err = s.Set(ctx, actor, server, request)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", server, err))
		}
	}

	return errors.Join(failures...)
}

// Set replaces a server's override.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who sets it.
//   - server: the server's name.
//   - request: the override.
//
// Returns:
//   - control.Override: the override set.
//   - error: [ErrInvalid] for an override that cannot apply such as one
//     longer than the longest allowed. [ErrForbidden], or a failure to read
//     the bounds or store the override.
func (s *Service) Set(ctx context.Context, actor Actor, server string, request Request) (control.Override, error) {
	bounds, err := s.cfg.Bounds.Overrides(ctx)
	if err != nil {
		return control.Override{}, fmt.Errorf("overrides: %w", err)
	}

	if request.Duration <= 0 || request.Duration > bounds.Longest {
		return control.Override{}, refusal.Newf(ErrInvalid, "an override lasts up to %s",
			defaults.Label(bounds.Longest))
	}

	allowed := actor.Role.Allows(auth.RoleOperator)
	if request.Kind == control.OverrideAuto {
		allowed = actor.Access.Can(access.HandToIDRAC)
	}

	if !allowed {
		return control.Override{}, ErrForbidden
	}

	override := control.Override{
		Expires: s.cfg.Now().Add(request.Duration), Actor: actor.Subject, Kind: request.Kind, Percent: request.Percent,
	}

	err = s.cfg.Book.Set(ctx, server, &override)
	if errors.Is(err, control.ErrOverride) {
		return control.Override{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	if err != nil {
		return control.Override{}, fmt.Errorf("overrides: %w", err)
	}

	s.audit(ctx, actor.Subject, ActionSet, server,
		fmt.Sprintf("%s %g%% for %s", override.Kind, override.Percent, request.Duration))

	return override, nil
}

// audit records a change. It logs a failure to record it.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who acted.
//   - action: what happened.
//   - server: the server.
//   - detail: context for it.
func (s *Service) audit(ctx context.Context, actor, action, server, detail string) {
	err := s.cfg.Audit.Audit(ctx, store.Event{
		Time: s.cfg.Now(), ID: 0, Actor: actor, Action: action, Server: server, Detail: detail,
	})
	if err != nil {
		s.cfg.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
}
