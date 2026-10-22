// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"time"

	"github.com/nicholas-fedor/gpsu/internal/store"
)

// wire is a backup as its file holds it. Its names stay fixed, so a file
// stays readable when the store's own types change.
type wire struct {
	// Users are every user.
	Users []wireUser `json:"users"`

	// Preferences are each user's preferences.
	Preferences []wirePreference `json:"preferences"`

	// Settings are every setting.
	Settings []wireSetting `json:"settings"`

	// Dashboards are every dashboard.
	Dashboards []wireDashboard `json:"dashboards"`

	// Tokens are every API token.
	Tokens []wireToken `json:"tokens"`
	// Header describes the backup.
	Header Header `json:"header"`
}

// wireUser is a user in a backup file.
type wireUser struct {
	// Created is when they first signed in.
	Created time.Time `json:"created"`

	// LastSeen is when they were last seen.
	LastSeen time.Time `json:"lastSeen"`

	// NotBefore ends every login started before it, or is the zero time.
	NotBefore time.Time `json:"notBefore"`

	// Subject is their identifier at the identity provider.
	Subject string `json:"subject"`

	// Name is their name.
	Name string `json:"name"`

	// Email is their email address.
	Email string `json:"email"`

	// GroupRole is the role their groups give.
	GroupRole string `json:"groupRole"`

	// RoleOverride is the role set in gpsu, or "".
	RoleOverride string `json:"roleOverride"`

	// Disabled blocks them from signing in.
	Disabled bool `json:"disabled"`
}

// wirePreference is a user's preferences in a backup file.
type wirePreference struct {
	// Updated is when they were saved.
	Updated time.Time `json:"updated"`

	// Subject is the user.
	Subject string `json:"subject"`

	// Value is the preferences as JSON.
	Value string `json:"value"`
}

// wireSetting is a setting in a backup file.
type wireSetting struct {
	// Updated is when it was saved.
	Updated time.Time `json:"updated"`

	// Name names it.
	Name string `json:"name"`

	// Value is its value as JSON.
	Value string `json:"value"`

	// UpdatedBy is who saved it.
	UpdatedBy string `json:"updatedBy"`
}

// wireDashboard is a dashboard in a backup file.
type wireDashboard struct {
	// Created is when it was created.
	Created time.Time `json:"created"`

	// Updated is when it was last changed.
	Updated time.Time `json:"updated"`

	// ID identifies it.
	ID string `json:"id"`

	// Owner is its owner's subject.
	Owner string `json:"owner"`

	// Name is its name.
	Name string `json:"name"`

	// Layout is its layout as JSON.
	Layout string `json:"layout"`

	// Shared reports a dashboard shown to everyone.
	Shared bool `json:"shared"`
}

// wireToken is an API token in a backup file. Only its secret's hash is
// kept.
type wireToken struct {
	// Created is when it was created.
	Created time.Time `json:"created"`

	// Expires is when it ends.
	Expires time.Time `json:"expires"`

	// LastUsed is when it was last used, or the zero time.
	LastUsed time.Time `json:"lastUsed"`

	// ID identifies it.
	ID string `json:"id"`

	// Subject is its owner.
	Subject string `json:"subject"`

	// Name is what its owner calls it.
	Name string `json:"name"`

	// SecretHash is the hash of its secret.
	SecretHash []byte `json:"secretHash"`
}

// wireOf converts a backup to its file's form.
//
// Parameters:
//   - file: the backup.
//
// Returns:
//   - wire: the file's form.
func wireOf(file *File) wire {
	state := &file.snapshot
	out := wire{
		Header: file.header, Users: make([]wireUser, 0, len(state.Users)),
		Preferences: make([]wirePreference, 0, len(state.Preferences)),
		Settings:    make([]wireSetting, 0, len(state.Settings)),
		Dashboards:  make([]wireDashboard, 0, len(state.Dashboards)), Tokens: make([]wireToken, 0, len(state.Tokens)),
	}

	for _, user := range state.Users {
		out.Users = append(out.Users, wireUser(user))
	}

	for _, preference := range state.Preferences {
		out.Preferences = append(out.Preferences, wirePreference(preference))
	}

	for _, setting := range state.Settings {
		out.Settings = append(out.Settings, wireSetting(setting))
	}

	for _, dashboard := range state.Dashboards {
		out.Dashboards = append(out.Dashboards, wireDashboard(dashboard))
	}

	for _, token := range state.Tokens {
		out.Tokens = append(out.Tokens, wireToken(token))
	}

	return out
}

// snapshot converts a file's form to the state it holds.
//
// Returns:
//   - store.Snapshot: the state.
func (w *wire) snapshot() store.Snapshot {
	state := store.Snapshot{
		Users: make([]store.User, 0, len(w.Users)), Preferences: make([]store.Preference, 0, len(w.Preferences)),
		Settings: make([]store.Setting, 0, len(w.Settings)), Dashboards: make([]store.Dashboard, 0, len(w.Dashboards)),
		Tokens: make([]store.Token, 0, len(w.Tokens)),
	}

	for _, user := range w.Users {
		state.Users = append(state.Users, store.User(user))
	}

	for _, preference := range w.Preferences {
		state.Preferences = append(state.Preferences, store.Preference(preference))
	}

	for _, setting := range w.Settings {
		state.Settings = append(state.Settings, store.Setting(setting))
	}

	for _, dashboard := range w.Dashboards {
		state.Dashboards = append(state.Dashboards, store.Dashboard(dashboard))
	}

	for _, token := range w.Tokens {
		state.Tokens = append(state.Tokens, store.Token(token))
	}

	return state
}
