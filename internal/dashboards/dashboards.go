// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboards

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Config is what a [Service] needs.
type Config struct {
	// Store keeps the dashboards.
	Store *store.Store

	// Access gives the limits.
	Access *access.Service

	// Now returns the current time.
	Now func() time.Time

	// Log records failures to write the audit log.
	Log control.Logger

	// Servers returns the servers gpsu controls.
	Servers func() []string
}

// Dashboard is a dashboard as one user sees it.
type Dashboard struct {
	// Created is when it was created.
	Created time.Time `json:"created"`

	// Updated is when it last changed.
	Updated time.Time `json:"updated"`

	// ID identifies it, or is "default" for the built-in one.
	ID string `json:"id"`

	// Owner is its owner's subject, or "" for the built-in one.
	Owner string `json:"owner"`

	// Name is what its owner called it.
	Name string `json:"name"`

	// Layout is its widgets.
	Layout Layout `json:"layout"`

	// Shared reports that others may see it.
	Shared bool `json:"shared"`

	// Editable reports that the user may change it.
	Editable bool `json:"editable"`
}

// Draft is a dashboard as a user saves it.
type Draft struct {
	// Name is what to call it.
	Name string `json:"name"`

	// Layout is its widgets.
	Layout Layout `json:"layout"`

	// Shared reports that others may see it.
	Shared bool `json:"shared"`
}

// Caller is the user acting and what their role may do.
type Caller struct {
	// Access is what their role may do.
	Access access.Policy

	// Subject is the user.
	Subject string
}

// Service keeps dashboards.
type Service struct {
	// cfg is the configuration.
	cfg Config
}

// builtIn is one of the built-in dashboards.
type builtIn struct {
	// id identifies it.
	id string

	// name names it.
	name string

	// span is the range it draws.
	span access.Range
}

// DefaultID is the ID of the built-in dashboard a user starts on. It draws
// the last 24 hours.
const DefaultID = "default"

// Admins have their own bounds. The limits do not apply to them.
const (
	// adminDashboards is the most dashboards an admin may own.
	adminDashboards = 50

	// adminWidgets is the most widgets on an admin's dashboard.
	adminWidgets = 48

	// adminSeries is the most series an admin's chart may draw.
	adminSeries = 24

	// maxName is the longest dashboard name in characters.
	maxName = 60
)

// keyError is the log key of an error.
const keyError = "error"

// builtIns are the built-in dashboards in tab order. Each draws the default
// layout over its range. A role that may not chart a range does not see its
// dashboard.
var builtIns = []builtIn{
	{id: DefaultID + "-1h", name: "Last hour", span: access.RangeHour},
	{id: DefaultID + "-6h", name: "Last 6 hours", span: access.RangeSixHours},
	{id: DefaultID, name: "Last 24 hours", span: access.RangeDay},
	{id: DefaultID + "-7d", name: "Last 7 days", span: access.RangeWeek},
}

// Errors.
var (
	// ErrInvalid reports a dashboard that cannot be saved.
	ErrInvalid = errors.New("dashboards: invalid dashboard")

	// ErrForbidden reports a change the caller may not make.
	ErrForbidden = errors.New("dashboards: not allowed for this role")

	// ErrNotFound reports a dashboard the caller cannot see.
	ErrNotFound = errors.New("dashboards: not found")

	// ErrTooMany reports a user who already owns as many dashboards as
	// allowed.
	ErrTooMany = errors.New("dashboards: too many dashboards")
)

// BuiltIn reports whether an ID names a built-in dashboard.
//
// Parameters:
//   - id: the dashboard's ID.
//
// Returns:
//   - bool: true for a built-in dashboard.
func BuiltIn(id string) bool {
	for _, shown := range builtIns {
		if shown.id == id {
			return true
		}
	}

	return false
}

// New returns a service.
//
// Parameters:
//   - cfg: the store, limits, clock, logger, and servers.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	return &Service{cfg: cfg}
}

// Create saves a new dashboard.
//
// Parameters:
//   - ctx: cancellation.
//   - caller: the user.
//   - draft: the dashboard.
//
// Returns:
//   - Dashboard: the saved dashboard.
//   - error: [ErrForbidden], [ErrInvalid], [ErrTooMany], or a failed
//     statement.
func (s *Service) Create(ctx context.Context, caller Caller, draft Draft) (Dashboard, error) {
	if !caller.Access.Can(access.BuildDashboards) || (draft.Shared && !caller.Access.Can(access.ShareDashboards)) {
		return Dashboard{}, ErrForbidden
	}

	limits, err := s.limits(ctx, caller)
	if err != nil {
		return Dashboard{}, err
	}

	layout, err := s.encode(&draft, limits)
	if err != nil {
		return Dashboard{}, err
	}

	own, err := s.cfg.Store.OwnDashboards(ctx, caller.Subject)
	if err != nil {
		return Dashboard{}, fmt.Errorf("dashboards: %w", err)
	}

	if len(own) >= limits.DashboardsPerUser {
		return Dashboard{}, refusal.Newf(ErrTooMany, "your role allows at most %d dashboards", limits.DashboardsPerUser)
	}

	now := s.cfg.Now()
	stored := store.Dashboard{
		Created: now, Updated: now, ID: rand.Text(), Owner: caller.Subject, Name: strings.TrimSpace(draft.Name),
		Layout: layout, Shared: draft.Shared,
	}

	err = s.cfg.Store.CreateDashboard(ctx, &stored)
	if err != nil {
		return Dashboard{}, fmt.Errorf("dashboards: %w", err)
	}

	if stored.Shared {
		s.audit(ctx, caller.Subject, "dashboard-share", stored.ID+" "+stored.Name)
	}

	return s.view(caller, &stored)
}

// Delete deletes a dashboard the caller may change. Its owner may change it.
// An admin may change a shared one.
//
// Parameters:
//   - ctx: cancellation.
//   - caller: the user.
//   - id: the dashboard.
//
// Returns:
//   - error: [ErrNotFound], [ErrForbidden], or a failed statement.
func (s *Service) Delete(ctx context.Context, caller Caller, id string) error {
	stored, err := s.editable(ctx, caller, id)
	if err != nil {
		return err
	}

	err = s.cfg.Store.DeleteDashboard(ctx, id)
	if err != nil {
		return fmt.Errorf("dashboards: %w", err)
	}

	if stored.Shared {
		s.audit(ctx, caller.Subject, "dashboard-delete", stored.ID+" "+stored.Name)
	}

	return nil
}

// Get returns a dashboard the caller may see. The caller may see their own
// and the built-in ones the site offers them. They may also see a shared one
// when their role may see shared dashboards.
//
// Parameters:
//   - ctx: cancellation.
//   - caller: the user.
//   - id: the dashboard.
//
// Returns:
//   - Dashboard: the dashboard.
//   - error: [ErrNotFound], or a failed query.
func (s *Service) Get(ctx context.Context, caller Caller, id string) (Dashboard, error) {
	if BuiltIn(id) {
		drawn, err := s.builtInsFor(ctx, caller)
		if err != nil {
			return Dashboard{}, err
		}

		for _, dashboard := range drawn {
			if dashboard.ID == id {
				return dashboard, nil
			}
		}

		return Dashboard{}, ErrNotFound
	}

	stored, err := s.cfg.Store.GetDashboard(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return Dashboard{}, ErrNotFound
	}

	if err != nil {
		return Dashboard{}, fmt.Errorf("dashboards: %w", err)
	}

	if stored.Owner != caller.Subject && (!stored.Shared || !caller.Access.Can(access.SeeSharedDashboards)) {
		return Dashboard{}, ErrNotFound
	}

	return s.view(caller, &stored)
}

// List returns the dashboards the caller may see. Their own come first. The
// shared ones follow when their role may see them. The built-in ones the site
// offers come last.
//
// Parameters:
//   - ctx: cancellation.
//   - caller: the user.
//
// Returns:
//   - []Dashboard: the dashboards.
//   - error: a failed query.
func (s *Service) List(ctx context.Context, caller Caller) ([]Dashboard, error) {
	drawn, err := s.builtInsFor(ctx, caller)
	if err != nil {
		return nil, err
	}

	stored, err := s.cfg.Store.OwnDashboards(ctx, caller.Subject)
	if err != nil {
		return nil, fmt.Errorf("dashboards: %w", err)
	}

	if caller.Access.Can(access.SeeSharedDashboards) {
		shared, err := s.cfg.Store.SharedDashboards(ctx)
		if err != nil {
			return nil, fmt.Errorf("dashboards: %w", err)
		}

		for i := range shared {
			if shared[i].Owner != caller.Subject {
				stored = append(stored, shared[i])
			}
		}
	}

	list := make([]Dashboard, 0, len(stored)+1)

	for i := range stored {
		dashboard, err := s.view(caller, &stored[i])
		if err != nil {
			return nil, err
		}

		list = append(list, dashboard)
	}

	return append(list, drawn...), nil
}

// Update replaces a dashboard the caller may change. Its owner may change it.
// An admin may change a shared one. The dashboard keeps its owner.
//
// Parameters:
//   - ctx: cancellation.
//   - caller: the user.
//   - id: the dashboard.
//   - draft: its new name, sharing, and layout.
//
// Returns:
//   - Dashboard: the saved dashboard.
//   - error: [ErrNotFound], [ErrForbidden], [ErrInvalid], or a failed
//     statement.
func (s *Service) Update(ctx context.Context, caller Caller, id string, draft Draft) (Dashboard, error) {
	stored, err := s.editable(ctx, caller, id)
	if err != nil {
		return Dashboard{}, err
	}

	if draft.Shared && !stored.Shared && !caller.Access.Can(access.ShareDashboards) {
		return Dashboard{}, ErrForbidden
	}

	limits, err := s.limits(ctx, caller)
	if err != nil {
		return Dashboard{}, err
	}

	stored.Layout, err = s.encode(&draft, limits)
	if err != nil {
		return Dashboard{}, err
	}

	wasShared := stored.Shared

	stored.Name, stored.Shared, stored.Updated = strings.TrimSpace(draft.Name), draft.Shared, s.cfg.Now()

	err = s.cfg.Store.UpdateDashboard(ctx, &stored)
	if err != nil {
		return Dashboard{}, fmt.Errorf("dashboards: %w", err)
	}

	if stored.Shared != wasShared {
		action := "dashboard-unshare"
		if stored.Shared {
			action = "dashboard-share"
		}

		s.audit(ctx, caller.Subject, action, stored.ID+" "+stored.Name)
	}

	return s.view(caller, &stored)
}

// audit records a change. It logs a failure to record it.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the user.
//   - action: what happened.
//   - detail: the dashboard.
func (s *Service) audit(ctx context.Context, actor, action, detail string) {
	err := s.cfg.Store.Audit(ctx, store.Event{
		Time: s.cfg.Now(), ID: 0, Actor: actor, Action: action, Server: "", Detail: detail,
	})
	if err != nil {
		s.cfg.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
}

// builtInsFor returns the built-in dashboards a caller may see. No one may
// change them. The site offers some of them. A caller whose role may chart
// none of those sees every one their role may chart. Everyone thus has at
// least one dashboard.
//
// Parameters:
//   - ctx: cancellation.
//   - caller: the user.
//
// Returns:
//   - []Dashboard: the dashboards in tab order.
//   - error: a failed query.
func (s *Service) builtInsFor(ctx context.Context, caller Caller) ([]Dashboard, error) {
	site, err := s.Site(ctx)
	if err != nil {
		return nil, err
	}

	servers := s.cfg.Servers()
	enabled := make([]Dashboard, 0, len(builtIns))
	allowed := make([]Dashboard, 0, len(builtIns))

	for _, shown := range builtIns {
		if !caller.Access.Allows(shown.span) {
			continue
		}

		dashboard := Dashboard{
			Created: time.Time{}, Updated: time.Time{}, ID: shown.id, Owner: "", Name: shown.name,
			Layout: DefaultOver(servers, shown.span), Shared: true, Editable: false,
		}

		allowed = append(allowed, dashboard)

		if site.enabled(shown.id) {
			enabled = append(enabled, dashboard)
		}
	}

	if len(enabled) == 0 {
		return allowed, nil
	}

	return enabled, nil
}

// editable returns a stored dashboard the caller may change. A caller may
// change their own while their role may build dashboards. An admin may change
// any shared one.
//
// Parameters:
//   - ctx: cancellation.
//   - caller: the user.
//   - id: the dashboard.
//
// Returns:
//   - store.Dashboard: the dashboard.
//   - error: [ErrNotFound], [ErrForbidden], or a failed query.
func (s *Service) editable(ctx context.Context, caller Caller, id string) (store.Dashboard, error) {
	if BuiltIn(id) {
		return store.Dashboard{}, ErrForbidden
	}

	visible, err := s.Get(ctx, caller, id)
	if err != nil {
		return store.Dashboard{}, err
	}

	if !visible.Editable {
		return store.Dashboard{}, ErrForbidden
	}

	stored, err := s.cfg.Store.GetDashboard(ctx, id)
	if err != nil {
		return store.Dashboard{}, fmt.Errorf("dashboards: %w", err)
	}

	return stored, nil
}

// encode validates a draft and encodes its layout.
//
// Parameters:
//   - draft: the draft.
//   - limits: the caller's limits.
//
// Returns:
//   - string: the layout as JSON.
//   - error: [ErrInvalid] describing the first problem.
func (s *Service) encode(draft *Draft, limits access.Limits) (string, error) {
	name := strings.TrimSpace(draft.Name)
	if name == "" || utf8.RuneCountInString(name) > maxName {
		return "", refusal.Newf(ErrInvalid, "a name must have 1 to %d characters", maxName)
	}

	if draft.Layout.Widgets == nil {
		draft.Layout.Widgets = []Widget{}
	}

	err := draft.Layout.validate(s.cfg.Servers(), limits.WidgetsPerDashboard, limits.SeriesPerChart)
	if err != nil {
		return "", err
	}

	layout, err := json.Marshal(draft.Layout) //nolint:errchkjson // Layout only holds strings, ints, and booleans.
	if err != nil {
		return "", fmt.Errorf("dashboards: encode layout: %w", err)
	}

	return string(layout), nil
}

// limits returns the caller's limits. Non-admins get the access settings'
// limits. Admins get wider bounds.
//
// Parameters:
//   - ctx: cancellation.
//   - caller: the user.
//
// Returns:
//   - access.Limits: the limits.
//   - error: a failure to read them.
func (s *Service) limits(ctx context.Context, caller Caller) (access.Limits, error) {
	if caller.Access.Role == auth.RoleAdmin {
		return access.Limits{
			DashboardsPerUser: adminDashboards, WidgetsPerDashboard: adminWidgets, SeriesPerChart: adminSeries,
		}, nil
	}

	limits, err := s.cfg.Access.Limits(ctx)
	if err != nil {
		return access.Limits{}, fmt.Errorf("dashboards: %w", err)
	}

	return limits, nil
}

// view converts a stored dashboard to how the caller sees it.
//
// Parameters:
//   - caller: the user.
//   - stored: the dashboard.
//
// Returns:
//   - Dashboard: the dashboard.
//   - error: a layout that no longer decodes.
func (s *Service) view(caller Caller, stored *store.Dashboard) (Dashboard, error) {
	var layout Layout

	err := json.Unmarshal([]byte(stored.Layout), &layout)
	if err != nil {
		return Dashboard{}, fmt.Errorf("dashboards: decode layout of %s: %w", stored.ID, err)
	}

	own := stored.Owner == caller.Subject && caller.Access.Can(access.BuildDashboards)
	admin := stored.Shared && caller.Access.Role == auth.RoleAdmin

	return Dashboard{
		Created: stored.Created, Updated: stored.Updated, ID: stored.ID, Owner: stored.Owner, Name: stored.Name,
		Layout: layout, Shared: stored.Shared, Editable: own || admin,
	}, nil
}
