// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboards

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Site is how the site offers dashboards to everyone.
type Site struct {
	// Start is the dashboard a user opens when they chose none, or "" for
	// the built-in one of the last 24 hours.
	Start string `json:"start"`
	// Hidden are the built-in dashboards an admin turned off. Built-in
	// dashboards gpsu adds later are enabled until an admin turns them off.
	Hidden []string `json:"hidden"`
}

// Choice is a dashboard an admin may pick.
type Choice struct {
	// ID identifies it.
	ID string `json:"id"`

	// Name names it.
	Name string `json:"name"`

	// BuiltIn reports that gpsu draws it.
	BuiltIn bool `json:"builtIn"`
}

// siteSetting is the name of the stored site choices.
const siteSetting = "dashboards"

// ErrInvalidSite reports site choices that cannot be saved.
var ErrInvalidSite = errors.New("dashboards: invalid site choices")

// BuiltIns returns the built-in dashboards in tab order.
//
// Returns:
//   - []Choice: the dashboards.
func BuiltIns() []Choice {
	choices := make([]Choice, 0, len(builtIns))
	for _, shown := range builtIns {
		choices = append(choices, Choice{ID: shown.id, Name: shown.name, BuiltIn: true})
	}

	return choices
}

// CopyName names a copy of a dashboard. It cuts the name to the longest a
// dashboard may have.
//
// Parameters:
//   - name: the dashboard's name.
//
// Returns:
//   - string: the copy's name.
func CopyName(name string) string {
	copied := []rune("Copy of " + name)
	if len(copied) > maxName {
		copied = copied[:maxName]
	}

	return strings.TrimSpace(string(copied))
}

// SaveSite replaces the site choices.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin to record in the audit log.
//   - site: the new choices.
//
// Returns:
//   - error: [ErrInvalidSite] describing the first problem, or a failed
//     statement.
func (s *Service) SaveSite(ctx context.Context, actor string, site Site) error {
	hidden := make([]string, 0, len(site.Hidden))

	for _, shown := range builtIns {
		if slices.Contains(site.Hidden, shown.id) {
			hidden = append(hidden, shown.id)
		}
	}

	site.Hidden = hidden

	err := s.validateSite(ctx, &site)
	if err != nil {
		return err
	}

	value, err := json.Marshal(site) //nolint:errchkjson // Site only holds strings.
	if err != nil {
		return fmt.Errorf("dashboards: encode: %w", err)
	}

	err = s.cfg.Store.PutSetting(ctx, siteSetting, string(value), s.cfg.Now(), actor)
	if err != nil {
		return fmt.Errorf("dashboards: %w", err)
	}

	s.audit(ctx, actor, "dashboards-site", site.describe())

	return nil
}

// Site returns the site choices that apply now. Stored choices that cannot
// be read are logged and replaced by the defaults.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - Site: the choices.
//   - error: a failed query.
func (s *Service) Site(ctx context.Context) (Site, error) {
	value, err := s.cfg.Store.Setting(ctx, siteSetting)

	switch {
	case errors.Is(err, store.ErrNotFound):
		return Site{Hidden: nil, Start: ""}, nil
	case err != nil:
		return Site{}, fmt.Errorf("dashboards: %w", err)
	default:
	}

	var site Site

	err = json.Unmarshal([]byte(value), &site)
	if err != nil {
		s.cfg.Log.Warn(ctx, "Stored dashboard choices are invalid, so the defaults apply", keyError, err)

		return Site{Hidden: nil, Start: ""}, nil
	}

	return site, nil
}

// StartChoices returns the dashboards an admin may pick as the start page.
// The built-in ones come first. The shared ones follow.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []Choice: the dashboards.
//   - error: a failed query.
func (s *Service) StartChoices(ctx context.Context) ([]Choice, error) {
	shared, err := s.cfg.Store.SharedDashboards(ctx)
	if err != nil {
		return nil, fmt.Errorf("dashboards: %w", err)
	}

	choices := BuiltIns()
	for i := range shared {
		choices = append(choices, Choice{ID: shared[i].ID, Name: shared[i].Name, BuiltIn: false})
	}

	return choices, nil
}

// validateSite checks site choices.
//
// Parameters:
//   - ctx: cancellation.
//   - site: the choices.
//
// Returns:
//   - error: [ErrInvalidSite] describing the first problem, or a failed
//     query.
func (s *Service) validateSite(ctx context.Context, site *Site) error {
	if len(site.Hidden) == len(builtIns) {
		return refusal.Newf(ErrInvalidSite, "enable at least one built-in dashboard")
	}

	start := site.Start
	if start == "" {
		start = DefaultID
	}

	if BuiltIn(start) {
		if !site.enabled(start) {
			return refusal.Newf(ErrInvalidSite, "pick a start page that is enabled")
		}

		return nil
	}

	stored, err := s.cfg.Store.GetDashboard(ctx, start)

	switch {
	case errors.Is(err, store.ErrNotFound), err == nil && !stored.Shared:
		return refusal.Newf(ErrInvalidSite, "the start page is not a shared dashboard")
	case err != nil:
		return fmt.Errorf("dashboards: %w", err)
	default:
		return nil
	}
}

// describe writes the choices for the audit log.
//
// Returns:
//   - string: the choices.
func (s *Site) describe() string {
	start := s.Start
	if start == "" {
		start = DefaultID
	}

	hidden := "none"
	if len(s.Hidden) > 0 {
		hidden = strings.Join(s.Hidden, " ")
	}

	return "start " + start + " · hidden " + hidden
}

// enabled reports whether a built-in dashboard is enabled.
//
// Parameters:
//   - id: the dashboard's ID.
//
// Returns:
//   - bool: true when no admin turned it off.
func (s *Site) enabled(id string) bool {
	return !slices.Contains(s.Hidden, id)
}
