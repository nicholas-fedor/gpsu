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

	// Longest caps the longest override. It comes from the configuration.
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

// Forget drops the cached defaults. The next read loads them again. A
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
//   - actor: the admin to record in the audit log.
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
	s.audit(ctx, actor, "defaults-reset", "")

	return nil
}

// Save replaces the defaults.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin to record in the audit log.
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
	s.audit(ctx, actor, "defaults-change", defaults.describe())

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

// audit records a change. It logs a failure to record it.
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

// load returns the defaults that apply. It reads them once. Stored defaults that
// a lowered cap leaves too long are fitted under it. Stored defaults that cannot
// be read are logged and replaced by the built-in ones.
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
			stored.fill(&builtin)

			stored.Overrides.fit(s.cfg.Longest)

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

// describe writes the defaults out for the audit log.
//
// Returns:
//   - string: the description.
func (d *Defaults) describe() string {
	return fmt.Sprintf("override presets %s, starting at %s, longest %s, hand all %s. Token lifetimes %s, "+
		"starting at %s, warning %s before the end.", labels(d.Overrides.Presets), Label(d.Overrides.Start),
		Label(d.Overrides.Longest), Label(d.Overrides.HandAll), labels(d.Tokens.Lifetimes), Label(d.Tokens.Start),
		Label(d.Tokens.Warning))
}

// fill gives the fields a stored row leaves out their built-in values. A row
// saved before a field existed so keeps its other choices.
//
// Parameters:
//   - builtin: the built-in defaults.
func (d *Defaults) fill(builtin *Defaults) {
	if d.Overrides.HandAll == 0 {
		d.Overrides.HandAll = builtin.Overrides.HandAll
	}
}

// validate reports defaults an admin may not pick.
//
// Parameters:
//   - choices: what each default may be.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (d *Defaults) validate(choices Choices) error {
	err := d.Overrides.validate(choices)
	if err != nil {
		return err
	}

	return d.Tokens.validate(choices)
}

// fit fits the override choices under a cap on the longest override. Presets
// longer than the cap are dropped. The built-in presets stand in when none
// is left. Handing all to the iDRAC lasts no longer than the cap.
//
// Parameters:
//   - longest: the cap.
func (o *Overrides) fit(longest time.Duration) {
	o.Longest = min(o.Longest, longest)

	o.Presets = upTo(o.Presets, o.Longest)
	if len(o.Presets) == 0 {
		o.Presets = upTo(builtinPresets, o.Longest)
	}

	o.Start = startOf(o.Presets, o.Start)
	o.HandAll = startOf(upTo(presetChoices, o.Longest), o.HandAll)
}

// validate reports override choices an admin may not pick.
//
// Parameters:
//   - choices: what each choice may be.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (o *Overrides) validate(choices Choices) error {
	switch {
	case !slices.Contains(choices.Longest, o.Longest):
		return fmt.Errorf("%w: the longest override must be one of %s", ErrInvalid, labels(choices.Longest))
	case !within(o.Presets, choices.Presets) || o.Presets[len(o.Presets)-1] > o.Longest:
		return fmt.Errorf("%w: offer at least one override preset, none longer than %s", ErrInvalid,
			Label(o.Longest))
	case !slices.Contains(o.Presets, o.Start):
		return fmt.Errorf("%w: an override form must start on an offered preset", ErrInvalid)
	case !slices.Contains(choices.Presets, o.HandAll) || o.HandAll > o.Longest:
		return fmt.Errorf("%w: handing all to the iDRAC may last up to %s", ErrInvalid, Label(o.Longest))
	default:
		return nil
	}
}

// validate reports API token choices an admin may not pick.
//
// Parameters:
//   - choices: what each choice may be.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (t *Tokens) validate(choices Choices) error {
	switch {
	case !within(t.Lifetimes, choices.Lifetimes):
		return fmt.Errorf("%w: offer at least one token lifetime", ErrInvalid)
	case !slices.Contains(t.Lifetimes, t.Start):
		return fmt.Errorf("%w: a token form must start on an offered lifetime", ErrInvalid)
	case !slices.Contains(choices.Warnings, t.Warning):
		return fmt.Errorf("%w: the expiry warning must be one of %s", ErrInvalid, labels(choices.Warnings))
	default:
		return nil
	}
}

// labels names durations as a list such as "1 hour, 2 hours".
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

// sorted returns durations from the shortest. It drops repeats.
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
