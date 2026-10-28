// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package access

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Settings are an admin's changes to the defaults. Anything left out keeps
// its default.
type Settings struct {
	// Roles are the changes to each role's policy.
	Roles map[auth.Role]Override `json:"roles,omitempty"`

	// Limits replace the default limits, or are nil.
	Limits *Limits `json:"limits,omitempty"`
}

// Override is an admin's change to one role's policy.
type Override struct {
	// Grants turn capabilities on or off.
	Grants map[Capability]bool `json:"grants,omitempty"`

	// LongestRange replaces the longest range, or is "".
	LongestRange Range `json:"longestRange,omitempty"`

	// TokenAccess replaces the token access, or is "".
	TokenAccess TokenAccess `json:"tokenAccess,omitempty"`
}

// Table is every role's policy and the limits as they apply now.
type Table struct {
	// Policies are each role's policy in order from viewer to admin.
	Policies []Policy `json:"policies"`

	// Limits are the limits.
	Limits Limits `json:"limits"`

	// Changed reports that an admin changed the defaults.
	Changed bool `json:"changed"`
}

// Config is what a [Service] needs.
type Config struct {
	// Store keeps the settings.
	Store *store.Store

	// Now returns the current time.
	Now func() time.Time

	// Log records settings that could not be read.
	Log control.Logger
}

// Service decides and changes what each role may do.
type Service struct {
	// settings caches the stored settings, or is nil until loaded.
	settings atomic.Pointer[Settings]

	// cfg is the configuration.
	cfg Config
}

// settingName is the setting that stores the access settings.
const settingName = "access"

// Bounds of the limits.
const (
	// maxDashboards is the most dashboards a limit may allow one user.
	maxDashboards = 50

	// maxWidgets is the most widgets a limit may allow one dashboard.
	maxWidgets = 48

	// maxSeries is the most series a limit may allow one chart.
	maxSeries = 24
)

// keyError is the log key of an error.
const keyError = "error"

// roles are the roles in order from the least to the most a user may do.
var roles = []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin}

// ErrInvalid reports settings an admin may not save.
var ErrInvalid = errors.New("access: invalid settings")

// New returns a service.
//
// Parameters:
//   - cfg: the store, clock, and logger.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	return &Service{settings: atomic.Pointer[Settings]{}, cfg: cfg}
}

// Forget drops the cached settings. The next read loads them again. A restore
// that replaces the stored settings calls it.
func (s *Service) Forget() {
	s.settings.Store(nil)
}

// Limits returns the limits that apply now.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - Limits: the limits.
//   - error: a failed query.
func (s *Service) Limits(ctx context.Context) (Limits, error) {
	settings, err := s.load(ctx)
	if err != nil {
		return Limits{}, err
	}

	if settings.Limits == nil {
		return DefaultLimits(), nil
	}

	return *settings.Limits, nil
}

// Policy returns what a role may do now.
//
// Parameters:
//   - ctx: cancellation.
//   - role: the role.
//
// Returns:
//   - Policy: the policy.
//   - error: a failed query.
func (s *Service) Policy(ctx context.Context, role auth.Role) (Policy, error) {
	settings, err := s.load(ctx)
	if err != nil {
		return Policy{}, err
	}

	return resolve(role, settings.Roles[role]), nil
}

// Reset returns every role to its defaults.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin the audit log names.
//
// Returns:
//   - error: a failed statement.
func (s *Service) Reset(ctx context.Context, actor string) error {
	err := s.cfg.Store.DeleteSetting(ctx, settingName)
	if err != nil {
		return fmt.Errorf("access: %w", err)
	}

	s.settings.Store(&Settings{Roles: nil, Limits: nil})
	s.audit(ctx, actor, "access-reset", "")

	return nil
}

// Save replaces the admin's changes to the defaults.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin the audit log names.
//   - settings: the changes.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem, or a failed
//     statement.
func (s *Service) Save(ctx context.Context, actor string, settings Settings) error {
	err := settings.validate()
	if err != nil {
		return err
	}

	value, err := json.Marshal(settings) //nolint:errchkjson // Settings only holds strings, booleans, and ints.
	if err != nil {
		return fmt.Errorf("access: encode settings: %w", err)
	}

	err = s.cfg.Store.PutSetting(ctx, settingName, string(value), s.cfg.Now(), actor)
	if err != nil {
		return fmt.Errorf("access: %w", err)
	}

	s.settings.Store(&settings)
	s.audit(ctx, actor, "access-change", string(value))

	return nil
}

// Table returns every role's policy and the limits for the Access page.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - Table: the policies and limits.
//   - error: a failed query.
func (s *Service) Table(ctx context.Context) (Table, error) {
	settings, err := s.load(ctx)
	if err != nil {
		return Table{}, err
	}

	table := Table{
		Policies: make([]Policy, 0, len(roles)), Limits: DefaultLimits(),
		Changed: len(settings.Roles) > 0 || settings.Limits != nil,
	}

	for _, role := range roles {
		table.Policies = append(table.Policies, resolve(role, settings.Roles[role]))
	}

	if settings.Limits != nil {
		table.Limits = *settings.Limits
	}

	return table, nil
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

// load returns the stored settings. It reads them only once. Settings that
// cannot be decoded are logged. The defaults replace them and lock down.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - *Settings: the settings.
//   - error: a failed query.
func (s *Service) load(ctx context.Context) (*Settings, error) {
	if cached := s.settings.Load(); cached != nil {
		return cached, nil
	}

	settings := &Settings{Roles: nil, Limits: nil}

	value, err := s.cfg.Store.Setting(ctx, settingName)

	switch {
	case errors.Is(err, store.ErrNotFound):
	case err != nil:
		return nil, fmt.Errorf("access: %w", err)
	default:
		var stored Settings

		err = json.Unmarshal([]byte(value), &stored)
		if err == nil {
			err = stored.validate()
		}

		if err != nil {
			s.cfg.Log.Warn(ctx, "Stored access settings are invalid, so the defaults apply", keyError, err)
		} else {
			settings = &stored
		}
	}

	s.settings.CompareAndSwap(nil, settings)

	return s.settings.Load(), nil
}

// validate reports changes an admin may not make.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (s *Settings) validate() error {
	for role, override := range s.Roles {
		err := override.validate(role)
		if err != nil {
			return err
		}
	}

	if limits := s.Limits; limits != nil && !limits.valid() {
		return refusal.Newf(ErrInvalid, "limits must be from 1 to %d dashboards, %d widgets, and %d series",
			maxDashboards, maxWidgets, maxSeries)
	}

	return nil
}

// validate reports changes an admin may not make to a role.
//
// Parameters:
//   - role: the role.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (o *Override) validate(role auth.Role) error {
	if role != auth.RoleViewer && role != auth.RoleOperator {
		return refusal.Newf(ErrInvalid, "only viewers and operators can change, not %q", role)
	}

	err := o.validateGrants(role)
	if err != nil {
		return err
	}

	if o.LongestRange != "" && !o.LongestRange.Valid() {
		return refusal.Newf(ErrInvalid, "unknown range %q", o.LongestRange)
	}

	if o.TokenAccess != "" && (!o.TokenAccess.Valid() || role != auth.RoleOperator) {
		return refusal.Newf(ErrInvalid, "token access %q cannot apply to %s", o.TokenAccess, role)
	}

	return nil
}

// validateGrants reports capabilities an admin may not change for a role.
//
// Parameters:
//   - role: the role.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (o *Override) validateGrants(role auth.Role) error {
	for capability := range o.Grants {
		if !slices.Contains(capabilities, capability) {
			return refusal.Newf(ErrInvalid, "unknown capability %q", capability)
		}

		if !Configurable(role, capability) {
			return refusal.Newf(ErrInvalid, "%s comes with the %s role", capability, role)
		}
	}

	return nil
}

// valid reports limits within their bounds.
//
// Returns:
//   - bool: true when every limit is at least 1 and at most its bound.
func (l *Limits) valid() bool {
	return between(l.DashboardsPerUser, maxDashboards) && between(l.WidgetsPerDashboard, maxWidgets) &&
		between(l.SeriesPerChart, maxSeries)
}

// between reports a limit from 1 to its bound.
//
// Parameters:
//   - value: the limit.
//   - bound: the most it may be.
//
// Returns:
//   - bool: true when it is within.
func between(value, bound int) bool {
	return value >= 1 && value <= bound
}

// resolve applies an admin's changes to a role's defaults.
//
// Parameters:
//   - role: the role.
//   - override: the changes.
//
// Returns:
//   - Policy: the policy.
func resolve(role auth.Role, override Override) Policy {
	policy := DefaultPolicy(role)

	for capability, granted := range override.Grants {
		if Configurable(role, capability) {
			policy.Grants[capability] = granted
		}
	}

	if override.LongestRange.Valid() && role != auth.RoleAdmin {
		policy.LongestRange = override.LongestRange
	}

	if override.TokenAccess.Valid() && role == auth.RoleOperator {
		policy.TokenAccess = override.TokenAccess
	}

	for capability, granted := range policy.Grants {
		if !granted {
			delete(policy.Grants, capability)
		}
	}

	return policy
}

// MaxLimits returns the most each limit may be.
//
// Returns:
//   - Limits: the bounds.
func MaxLimits() Limits {
	return Limits{DashboardsPerUser: maxDashboards, WidgetsPerDashboard: maxWidgets, SeriesPerChart: maxSeries}
}
