// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package defaults

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Config is what a [Service] needs.
type Config struct {
	// Store keeps the defaults.
	Store *store.Store

	// Now returns the current time.
	Now func() time.Time

	// Log records defaults that could not be read.
	Log control.Logger

	// Longest caps the longest override, from the configuration.
	Longest time.Duration
}

// Service keeps the defaults and changes them.
type Service struct {
	// defaults caches the defaults that apply, or is nil until loaded.
	defaults atomic.Pointer[Defaults]

	// cfg is the configuration.
	cfg Config
}

// settingName is the setting that stores the defaults.
const settingName = "defaults"

// keyError is the log key of an error.
const keyError = "error"

// ErrInvalid reports defaults an admin may not save.
var ErrInvalid = errors.New("defaults: invalid defaults")

// New returns a service.
//
// Parameters:
//   - cfg: the store, clock, logger, and cap.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	return &Service{defaults: atomic.Pointer[Defaults]{}, cfg: cfg}
}

// Choices returns what an admin may pick each default from.
//
// Returns:
//   - Choices: the choices.
func (s *Service) Choices() Choices {
	return ChoicesUnder(s.cfg.Longest)
}

// Forget drops the cached defaults, so the next read loads them again. A
// restore that replaces the stored defaults calls it.
func (s *Service) Forget() {
	s.defaults.Store(nil)
}

// Get returns the defaults that apply now.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - Defaults: the defaults.
//   - error: a failed query.
func (s *Service) Get(ctx context.Context) (Defaults, error) {
	defaults, err := s.load(ctx)
	if err != nil {
		return Defaults{}, err
	}

	return *defaults, nil
}

// LongestOverride returns the longest an override may last now.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - [time.Duration]: the longest.
//   - error: a failed query.
func (s *Service) LongestOverride(ctx context.Context) (time.Duration, error) {
	defaults, err := s.load(ctx)
	if err != nil {
		return 0, err
	}

	return defaults.Overrides.Longest, nil
}

// Overrides returns the override choices that apply now.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - Overrides: the choices.
//   - error: a failed query.
func (s *Service) Overrides(ctx context.Context) (Overrides, error) {
	defaults, err := s.load(ctx)
	if err != nil {
		return Overrides{}, err
	}

	return defaults.Overrides, nil
}

// Reset returns every default to its built-in value.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin, for the audit log.
//
// Returns:
//   - error: a failed statement.
func (s *Service) Reset(ctx context.Context, actor string) error {
	err := s.cfg.Store.DeleteSetting(ctx, settingName)
	if err != nil {
		return fmt.Errorf("defaults: %w", err)
	}

	builtin := Builtin(s.cfg.Longest)
	s.defaults.Store(&builtin)
	s.audit(ctx, actor, "reset defaults", "")

	return nil
}

// Save replaces the defaults.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin, for the audit log.
//   - defaults: the new defaults.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem, or a failed
//     statement.
func (s *Service) Save(ctx context.Context, actor string, defaults Defaults) error {
	defaults.Overrides.Presets = sorted(defaults.Overrides.Presets)
	defaults.Tokens.Lifetimes = sorted(defaults.Tokens.Lifetimes)

	err := defaults.validate(s.Choices())
	if err != nil {
		return err
	}

	value, err := json.Marshal(defaults) //nolint:errchkjson // Defaults only holds durations.
	if err != nil {
		return fmt.Errorf("defaults: encode: %w", err)
	}

	err = s.cfg.Store.PutSetting(ctx, settingName, string(value), s.cfg.Now(), actor)
	if err != nil {
		return fmt.Errorf("defaults: %w", err)
	}

	defaults.Changed = true
	s.defaults.Store(&defaults)
	s.audit(ctx, actor, "change defaults", defaults.describe())

	return nil
}

// Tokens returns the API token choices that apply now.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - Tokens: the choices.
//   - error: a failed query.
func (s *Service) Tokens(ctx context.Context) (Tokens, error) {
	defaults, err := s.load(ctx)
	if err != nil {
		return Tokens{}, err
	}

	return defaults.Tokens, nil
}

// audit records a change, logging a failure to record it.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - action: what happened.
//   - detail: the change.
func (s *Service) audit(ctx context.Context, actor, action, detail string) {
	err := s.cfg.Store.Audit(ctx, store.Event{
		Time: s.cfg.Now(), ID: 0, Actor: actor, Action: action, Server: "", Detail: detail,
	})
	if err != nil {
		s.cfg.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
}

// load returns the defaults that apply, reading them once. Stored defaults
// that a lowered cap leaves too long are fitted under it. Stored defaults
// that cannot be read are logged and replaced by the built-in ones.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - *Defaults: the defaults.
//   - error: a failed query.
func (s *Service) load(ctx context.Context) (*Defaults, error) {
	if cached := s.defaults.Load(); cached != nil {
		return cached, nil
	}

	builtin := Builtin(s.cfg.Longest)
	defaults := &builtin

	value, err := s.cfg.Store.Setting(ctx, settingName)

	switch {
	case errors.Is(err, store.ErrNotFound):
	case err != nil:
		return nil, fmt.Errorf("defaults: %w", err)
	default:
		var stored Defaults

		err = json.Unmarshal([]byte(value), &stored)
		if err == nil {
			stored.Overrides = stored.Overrides.fit(s.cfg.Longest)
			err = stored.validate(s.Choices())
		}

		if err != nil {
			s.cfg.Log.Warn(ctx, "Stored defaults are invalid, so the built-in ones apply", keyError, err)
		} else {
			stored.Changed = true
			defaults = &stored
		}
	}

	s.defaults.CompareAndSwap(nil, defaults)

	return s.defaults.Load(), nil
}

// describe says what the defaults are, for the audit log.
//
// Returns:
//   - string: the description.
func (d *Defaults) describe() string {
	return fmt.Sprintf("override presets %s, starting at %s, longest %s. Token lifetimes %s, starting at %s, "+
		"warning %s before the end.", labels(d.Overrides.Presets), Label(d.Overrides.Start),
		Label(d.Overrides.Longest), labels(d.Tokens.Lifetimes), Label(d.Tokens.Start), Label(d.Tokens.Warning))
}

// validate reports defaults an admin may not pick.
//
// Parameters:
//   - choices: what each default may be.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (d *Defaults) validate(choices Choices) error {
	overrides, tokens := &d.Overrides, &d.Tokens

	switch {
	case !slices.Contains(choices.Longest, overrides.Longest):
		return fmt.Errorf("%w: the longest override must be one of %s", ErrInvalid, labels(choices.Longest))
	case !within(overrides.Presets, choices.Presets) || overrides.Presets[len(overrides.Presets)-1] > overrides.Longest:
		return fmt.Errorf("%w: offer at least one override preset, none longer than %s", ErrInvalid,
			Label(overrides.Longest))
	case !slices.Contains(overrides.Presets, overrides.Start):
		return fmt.Errorf("%w: an override form must start on an offered preset", ErrInvalid)
	case !within(tokens.Lifetimes, choices.Lifetimes):
		return fmt.Errorf("%w: offer at least one token lifetime", ErrInvalid)
	case !slices.Contains(tokens.Lifetimes, tokens.Start):
		return fmt.Errorf("%w: a token form must start on an offered lifetime", ErrInvalid)
	case !slices.Contains(choices.Warnings, tokens.Warning):
		return fmt.Errorf("%w: the expiry warning must be one of %s", ErrInvalid, labels(choices.Warnings))
	default:
		return nil
	}
}

// fit fits the override choices under a cap on the longest override. Presets
// longer than the cap are dropped. The built-in presets stand in when none
// is left.
//
// Parameters:
//   - longest: the cap.
//
// Returns:
//   - Overrides: the fitted choices.
func (o Overrides) fit(longest time.Duration) Overrides {
	o.Longest = min(o.Longest, longest)

	o.Presets = upTo(o.Presets, o.Longest)
	if len(o.Presets) == 0 {
		o.Presets = upTo(builtinPresets, o.Longest)
	}

	o.Start = startOf(o.Presets, o.Start)

	return o
}

// labels names durations as a list, such as "1 hour, 2 hours".
//
// Parameters:
//   - durations: the durations.
//
// Returns:
//   - string: the list.
func labels(durations []time.Duration) string {
	names := make([]string, 0, len(durations))
	for _, duration := range durations {
		names = append(names, Label(duration))
	}

	return strings.Join(names, ", ")
}

// sorted returns durations from the shortest, without repeats.
//
// Parameters:
//   - durations: the durations.
//
// Returns:
//   - []time.Duration: the sorted durations.
func sorted(durations []time.Duration) []time.Duration {
	durations = slices.Clone(durations)
	slices.Sort(durations)

	return slices.Compact(durations)
}

// within reports durations that are not empty and that each come from the
// allowed ones.
//
// Parameters:
//   - durations: the durations.
//   - allowed: the durations allowed.
//
// Returns:
//   - bool: true when every duration is allowed.
func within(durations, allowed []time.Duration) bool {
	if len(durations) == 0 {
		return false
	}

	for _, duration := range durations {
		if !slices.Contains(allowed, duration) {
			return false
		}
	}

	return true
}
