// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Store keeps the limits in the settings table and the browser logins they
// end. [store.Store] implements it.
type Store interface {
	// Setting returns the JSON document stored under a setting's name.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the setting's name.
	//
	// Returns:
	//   - string: the document.
	//   - error: [store.ErrNotFound] when it was never stored, or a failed
	//     query.
	Setting(ctx context.Context, name string) (string, error)

	// PutSetting stores a setting's JSON document.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the setting's name.
	//   - value: the document.
	//   - at: when it changed.
	//   - by: who changed it.
	//
	// Returns:
	//   - error: a failed statement.
	PutSetting(ctx context.Context, name, value string, at time.Time, by string) error

	// DeleteSetting deletes a setting.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the setting's name.
	//
	// Returns:
	//   - error: a failed statement.
	DeleteSetting(ctx context.Context, name string) error

	// ExpireBrowserLogins sets when each browser login that has not ended
	// ends.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - expiry: when a login ends from when it began and when it was last
	//     used.
	//
	// Returns:
	//   - error: a failed query or statement.
	ExpireBrowserLogins(ctx context.Context, expiry func(created, lastSeen time.Time) time.Time) error

	// Audit records an event.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - event: the event.
	//
	// Returns:
	//   - error: a failed statement.
	Audit(ctx context.Context, event store.Event) error
}

// Logger records what the service does.
type Logger interface {
	// Warn records a failure that gpsu works around.
	//
	// Parameters:
	//   - ctx: the request's context.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Warn(ctx context.Context, msg string, args ...any)
}

// Config is what a [Service] needs.
type Config struct {
	// Store keeps the limits.
	Store Store

	// Log records what the service does.
	Log Logger

	// Now returns the current time.
	Now func() time.Time
}

// Service keeps the limits on signing in.
type Service struct {
	// cfg is what the service needs.
	cfg Config

	// set caches the limits an admin set, or is nil before they are read.
	set atomic.Pointer[Limits]

	// mu serializes changes.
	mu sync.Mutex
}

// Settings names and audit actions.
const (
	// settingName names the setting that holds the limits.
	settingName = "sign-in-limits"

	// actionSaved records limits an admin saved.
	actionSaved = "sign-in-limits-saved"

	// actionReset records limits returned to their defaults.
	actionReset = "sign-in-limits-reset"

	// keyError is the log key of an error.
	keyError = "error"

	// reloadTimeout bounds applying the limits again after a restore.
	reloadTimeout = 30 * time.Second
)

// New returns a service.
//
// Parameters:
//   - cfg: what the service needs.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	return &Service{cfg: cfg, set: atomic.Pointer[Limits]{}, mu: sync.Mutex{}}
}

// Forget drops the cached limits after a restore replaced the settings. It
// then ends the browser logins past the restored limits.
func (s *Service) Forget() {
	s.set.Store(nil)

	ctx, cancel := context.WithTimeout(context.Background(), reloadTimeout)
	defer cancel()

	err := s.Start(ctx)
	if err != nil {
		s.cfg.Log.Warn(ctx, "Applying the sign-in limits after a restore failed", keyError, err)
	}
}

// Limits returns the limits in force. An unset limit has its default.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - Limits: the limits.
//   - error: a failed query, or a stored document that does not read.
func (s *Service) Limits(ctx context.Context) (Limits, error) {
	set, err := s.Set(ctx)
	if err != nil {
		return Limits{}, err
	}

	return set.withDefaults(), nil
}

// Reset returns every limit to its default.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin's subject.
//
// Returns:
//   - error: a failed statement.
func (s *Service) Reset(ctx context.Context, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	err := s.cfg.Store.DeleteSetting(ctx, settingName)
	if err != nil {
		return fmt.Errorf("signin: %w", err)
	}

	return s.applied(ctx, actor, actionReset, &Limits{})
}

// Save replaces the limits an admin set. A zero limit keeps its default.
// Every browser login past its new end ends at once.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin's subject.
//   - set: the limits.
//
// Returns:
//   - error: [ErrInvalid] saying what to fix, or a failed statement.
func (s *Service) Save(ctx context.Context, actor string, set *Limits) error {
	err := set.check()
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	value, _ := json.Marshal(set.Text())

	err = s.cfg.Store.PutSetting(ctx, settingName, string(value), s.cfg.Now(), actor)
	if err != nil {
		return fmt.Errorf("signin: %w", err)
	}

	return s.applied(ctx, actor, actionSaved, set)
}

// Set returns the limits an admin set. An unset limit is zero.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - Limits: the limits set.
//   - error: a failed query, or a stored document that does not read.
func (s *Service) Set(ctx context.Context) (Limits, error) {
	cached := s.set.Load()
	if cached != nil {
		return *cached, nil
	}

	value, err := s.cfg.Store.Setting(ctx, settingName)
	if errors.Is(err, store.ErrNotFound) {
		s.set.Store(&Limits{})

		return Limits{}, nil
	}

	if err != nil {
		return Limits{}, fmt.Errorf("signin: %w", err)
	}

	var text Text

	err = json.Unmarshal([]byte(value), &text)
	if err != nil {
		return Limits{}, fmt.Errorf("signin: read the limits: %w", err)
	}

	set, err := text.Limits()
	if err != nil {
		return Limits{}, fmt.Errorf("signin: read the limits: %w", err)
	}

	s.set.Store(&set)

	return set, nil
}

// Start ends the browser logins past the limits in force. Limits changed in
// the database while gpsu was stopped then hold from its start.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a failed query or statement.
func (s *Service) Start(ctx context.Context) error {
	limits, err := s.Limits(ctx)
	if err != nil {
		return err
	}

	err = s.cfg.Store.ExpireBrowserLogins(ctx, limits.Expiry)
	if err != nil {
		return fmt.Errorf("signin: %w", err)
	}

	return nil
}

// applied caches the new limits, ends the logins past them, and records the
// change.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin's subject.
//   - action: the audit action.
//   - set: the limits set.
//
// Returns:
//   - error: a failed statement.
func (s *Service) applied(ctx context.Context, actor, action string, set *Limits) error {
	s.set.Store(set)

	err := s.cfg.Store.ExpireBrowserLogins(ctx, set.withDefaults().Expiry)
	if err != nil {
		return fmt.Errorf("signin: %w", err)
	}

	err = s.cfg.Store.Audit(ctx, store.Event{
		Time: s.cfg.Now(), ID: 0, Actor: actor, Action: action, Server: "", Detail: "",
	})
	if err != nil {
		s.cfg.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}

	return nil
}
