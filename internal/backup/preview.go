// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"fmt"
	"slices"

	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Preview says what a restore of each section would change.
type Preview struct {
	// Settings names the settings a restore would change.
	Settings []string

	// Users is what restoring the users would change.
	Users UserChanges

	// DashboardsGone counts the dashboards made since the backup, which a
	// restore removes.
	DashboardsGone int

	// TokensGone counts the API tokens made since the backup, which stop
	// working after a restore.
	TokensGone int

	// Dashboards counts the backup's dashboards.
	Dashboards int

	// Tokens counts the backup's API tokens.
	Tokens int
}

// UserChanges are what restoring the users would change.
type UserChanges struct {
	// Changes say, for each user whose role or state goes back, what changes.
	Changes []string

	// Count counts the backup's users.
	Count int

	// LocksOut reports that the admin restoring would no longer be an
	// enabled admin.
	LocksOut bool
}

// Preview compares a backup with the current state.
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

	restored := &file.snapshot

	dashboardID := func(dashboard store.Dashboard) string { return dashboard.ID }
	tokenID := func(token store.Token) string { return token.ID }

	return Preview{
		Users:          usersPreview(current.Users, restored.Users, actor),
		Settings:       settingsChanged(current.Settings, restored.Settings),
		DashboardsGone: countMissing(current.Dashboards, restored.Dashboards, dashboardID),
		TokensGone:     countMissing(current.Tokens, restored.Tokens, tokenID),
		Dashboards:     len(restored.Dashboards), Tokens: len(restored.Tokens),
	}, nil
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

// roleOf returns a stored user's effective role.
//
// Parameters:
//   - user: the user.
//
// Returns:
//   - string: the role set in gpsu, or else the one their groups give.
func roleOf(user *store.User) string {
	if user.RoleOverride != "" {
		return user.RoleOverride
	}

	return user.GroupRole
}

// settingsChanged names the settings a restore would add, change, or drop.
//
// Parameters:
//   - current: the settings now.
//   - restored: the backup's settings.
//
// Returns:
//   - []string: the names, sorted.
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

		if from, to := roleOf(user), roleOf(back); from != to {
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

		if back.Subject == actor && (back.Disabled || roleOf(back) != "admin") {
			changes.LocksOut = true
		}
	}

	return changes
}

// nameOf returns a stored user's name, or their subject without one.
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

// roleName names a role, or says there is none.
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
