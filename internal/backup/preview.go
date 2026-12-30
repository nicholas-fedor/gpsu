// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Preview says what a restore of each section would change.
type Preview struct {
	// Curves is what restoring the curves would change, or nil for a backup
	// without curves.
	Curves *CurveChanges

	// Servers is what restoring the servers would change, or nil for a
	// backup without servers.
	Servers *ServerChanges
	// Settings names the settings and themes a restore would change.
	Settings []string

	// Users is what restoring the users would change.
	Users UserChanges

	// DashboardsGone counts the dashboards made since the backup. A restore
	// removes them.
	DashboardsGone int

	// TokensGone counts the API tokens made since the backup. They stop working
	// after a restore.
	TokensGone int

	// Dashboards counts the backup's dashboards.
	Dashboards int

	// Tokens counts the backup's API tokens.
	Tokens int

	// OwnerKept reports that the owner's account and API tokens stay as they
	// are, because someone else restores. The other fields leave them out.
	OwnerKept bool
}

// CurveChanges are what restoring the curves would change.
type CurveChanges struct {
	// Changes say what each server would run after the restore. They cover
	// only servers whose curve would change.
	Changes []string

	// Revisions counts the backup's revisions.
	Revisions int

	// Gone counts the revisions made since the backup. A restore removes them.
	Gone int

	// Fresh reports that gpsu has no revisions now. That is the case on a new
	// deployment.
	Fresh bool
}

// ServerChanges are what restoring the servers would change.
type ServerChanges struct {
	// Changes say what happens to each server that would differ. Each one's
	// controller restarts. A server that goes away hands its fans to the
	// iDRAC.
	Changes []string

	// Count counts the backup's servers.
	Count int

	// Fresh reports that gpsu has no servers now. That is the case on a new
	// deployment.
	Fresh bool
}

// UserChanges are what restoring the users would change.
type UserChanges struct {
	// Changes say what changes for each user whose role or state goes back.
	Changes []string

	// Count counts the backup's users.
	Count int

	// LocksOut reports that the admin restoring would no longer be an
	// enabled admin.
	LocksOut bool
}

// Preview compares a backup with the current state. It covers only what the
// admin may restore.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin who would restore.
//   - file: the backup.
//
// Returns:
//   - Preview: what a restore would change.
//   - error: a failed query.
func (s *Service) Preview(ctx context.Context, actor string, file *File) (Preview, error) {
	current, err := s.cfg.Store.Snapshot(ctx)
	if err != nil {
		return Preview{}, fmt.Errorf("backup: preview: %w", err)
	}

	owner, err := s.cfg.Store.Owner(ctx)
	if err != nil {
		return Preview{}, fmt.Errorf("backup: preview: %w", err)
	}

	current, _ = current.RestorableBy(actor, owner)

	restored, kept := file.snapshot.RestorableBy(actor, owner)

	dashboardID := func(dashboard store.Dashboard) string { return dashboard.ID }
	tokenID := func(token store.Token) string { return token.ID }

	return Preview{
		Users: usersPreview(current.Users, restored.Users, actor),
		Settings: append(settingsChanged(current.Settings, restored.Settings),
			themesChanged(current.Themes, restored.Themes)...),
		DashboardsGone: countMissing(current.Dashboards, restored.Dashboards, dashboardID),
		TokensGone:     countMissing(current.Tokens, restored.Tokens, tokenID),
		Dashboards:     len(restored.Dashboards), Tokens: len(restored.Tokens),
		OwnerKept: kept != "",
		Curves:    curvesPreview(current.Curves, restored.Curves),
		Servers:   serversPreview(current.Inventory, restored.Inventory),
	}, nil
}

// curvesPreview says what restoring the curves would change.
//
// Parameters:
//   - current: the curves now, or nil for none.
//   - restored: the backup's curves, or nil for a backup without them.
//
// Returns:
//   - *CurveChanges: the changes, or nil for a backup without curves.
func curvesPreview(current, restored *store.Curves) *CurveChanges {
	if restored == nil {
		return nil
	}

	if current == nil {
		current = &store.Curves{Revisions: nil, States: nil}
	}

	revisionID := func(revision store.Revision) string { return strconv.FormatInt(revision.ID, 10) }

	return &CurveChanges{
		Changes:   runningChanges(current.States, restored.States),
		Revisions: len(restored.Revisions), Gone: countMissing(current.Revisions, restored.Revisions, revisionID),
		Fresh: len(current.Revisions) == 0,
	}
}

// runningChanges says what each server would run after a restore. It covers
// only servers whose running revision the restore would change.
//
// Parameters:
//   - current: the states now.
//   - restored: the backup's states.
//
// Returns:
//   - []string: the changes by server name.
func runningChanges(current, restored []store.CurveState) []string {
	running := func(states []store.CurveState) map[string]int64 {
		ids := make(map[string]int64, len(states))
		for _, state := range states {
			ids[state.Server] = state.RevisionID
		}

		return ids
	}

	now, then := running(current), running(restored)

	servers := slices.Collect(maps.Keys(now))
	for server := range then {
		if _, ok := now[server]; !ok {
			servers = append(servers, server)
		}
	}

	slices.Sort(servers)

	var changes []string

	for _, server := range servers {
		switch id := then[server]; id {
		case now[server]:
		case 0:
			changes = append(changes, server+" goes back to its template's curve")
		default:
			changes = append(changes, server+" runs revision "+strconv.FormatInt(id, 10))
		}
	}

	return changes
}

// serversPreview says what restoring the servers would change.
//
// Parameters:
//   - current: the servers now, or nil for none.
//   - restored: the backup's servers, or nil for a backup without them.
//
// Returns:
//   - *ServerChanges: the changes, or nil for a backup without servers.
func serversPreview(current, restored *store.Inventory) *ServerChanges {
	if restored == nil {
		return nil
	}

	if current == nil {
		current = &store.Inventory{Servers: nil}
	}

	now, then := serversByName(current.Servers), serversByName(restored.Servers)
	names := slices.Collect(maps.Keys(now))

	for name := range then {
		if _, ok := now[name]; !ok {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	var changes []string

	for _, name := range names {
		if change := serverChange(now[name], then[name]); change != "" {
			changes = append(changes, name+" "+change)
		}
	}

	return &ServerChanges{Changes: changes, Count: len(restored.Servers), Fresh: len(current.Servers) == 0}
}

// serverChange says what restoring one server would do to it.
//
// Parameters:
//   - before: the server now, or nil for none.
//   - after: the backup's server, or nil for none.
//
// Returns:
//   - string: the change without the server's name, or "" for none.
func serverChange(before, after *store.Server) string {
	switch {
	case after == nil:
		return "goes away"
	case before == nil:
		return "comes back"
	case before.Settings != after.Settings || before.KeyID != after.KeyID ||
		!bytes.Equal(before.SealedPassword, after.SealedPassword):
		return "goes back to its earlier settings"
	default:
		return ""
	}
}

// serversByName indexes servers by name.
//
// Parameters:
//   - servers: the servers.
//
// Returns:
//   - map[string]*store.Server: the servers by name.
func serversByName(servers []store.Server) map[string]*store.Server {
	named := make(map[string]*store.Server, len(servers))
	for i := range servers {
		named[servers[i].Name] = &servers[i]
	}

	return named
}

// countMissing counts what is now but not in the backup.
//
// Parameters:
//   - current: what is now.
//   - restored: what the backup holds.
//   - key: identifies an item.
//
// Returns:
//   - int: how many are missing from the backup.
func countMissing[T any](current, restored []T, key func(T) string) int {
	kept := make(map[string]bool, len(restored))
	for _, item := range restored {
		kept[key(item)] = true
	}

	missing := 0

	for _, item := range current {
		if !kept[key(item)] {
			missing++
		}
	}

	return missing
}

// settingsChanged names the settings a restore would change. That includes
// settings it would add or drop.
//
// Parameters:
//   - current: the settings now.
//   - restored: the backup's settings.
//
// Returns:
//   - []string: the names in sorted order.
func settingsChanged(current, restored []store.Setting) []string {
	now := make(map[string]string, len(current))
	for _, setting := range current {
		now[setting.Name] = setting.Value
	}

	var changed []string

	for _, setting := range restored {
		if value, ok := now[setting.Name]; !ok || value != setting.Value {
			changed = append(changed, setting.Name)
		}

		delete(now, setting.Name)
	}

	for name := range now {
		changed = append(changed, name)
	}

	slices.Sort(changed)

	return changed
}

// themesChanged names the themes a restore would add, change, or remove.
//
// Parameters:
//   - current: the themes now.
//   - restored: the backup's themes.
//
// Returns:
//   - []string: an entry such as "theme Ops Night" for each, by name.
func themesChanged(current, restored []store.Theme) []string {
	now := make(map[string]store.Theme, len(current))
	for _, theme := range current {
		now[theme.ID] = theme
	}

	var changed []string

	for _, theme := range restored {
		if before, ok := now[theme.ID]; !ok || before.Name != theme.Name || before.Document != theme.Document {
			changed = append(changed, "theme "+theme.Name)
		}

		delete(now, theme.ID)
	}

	for _, theme := range now {
		changed = append(changed, "theme "+theme.Name)
	}

	slices.Sort(changed)

	return changed
}

// usersPreview says what restoring the users would change.
//
// Parameters:
//   - current: the users now.
//   - restored: the backup's users.
//   - actor: the admin who would restore.
//
// Returns:
//   - UserChanges: the changes.
func usersPreview(current, restored []store.User, actor string) UserChanges {
	now := make(map[string]*store.User, len(current))
	for i := range current {
		now[current[i].Subject] = &current[i]
	}

	changes := UserChanges{Changes: nil, Count: len(restored), LocksOut: false}

	for i := range restored {
		back := &restored[i]

		user, ok := now[back.Subject]
		if !ok {
			changes.Changes = append(changes.Changes, nameOf(back)+" comes back")

			continue
		}

		if from, to := user.Role(), back.Role(); from != to {
			changes.Changes = append(changes.Changes, fmt.Sprintf("%s's role goes from %s to %s", nameOf(back),
				roleName(from), roleName(to)))
		}

		if user.Disabled != back.Disabled {
			state := "enabled again"
			if back.Disabled {
				state = "disabled"
			}

			changes.Changes = append(changes.Changes, nameOf(back)+" is "+state)
		}

		if back.Subject == actor && (back.Disabled || back.Role() != "admin") {
			changes.LocksOut = true
		}
	}

	return changes
}

// nameOf returns a stored user's name. A user without one gets their subject.
//
// Parameters:
//   - user: the user.
//
// Returns:
//   - string: the name.
func nameOf(user *store.User) string {
	if user.Name == "" {
		return user.Subject
	}

	return user.Name
}

// roleName names a role or says there is none.
//
// Parameters:
//   - role: the role, or "".
//
// Returns:
//   - string: its name.
func roleName(role string) string {
	if role == "" {
		return "no role"
	}

	return role
}
