// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"time"

	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// wire is a backup as its file holds it. Its names stay fixed. A file then
// stays readable when the store's own types change.
type wire struct {
	// Users are every user.
	Users []wireUser `json:"users"`

	// Accounts are every local account made in the web UI, with its password
	// hash. A backup made before gpsu kept them has none.
	Accounts []wireAccount `json:"accounts,omitempty"`

	// TOTPFactors are every local account's authenticator app with its
	// encrypted secret. A backup made before gpsu kept them has none.
	TOTPFactors []wireTOTP `json:"totpFactors,omitempty"`

	// RecoveryCodes are every unused recovery code's hash. A backup made
	// before gpsu kept them has none.
	RecoveryCodes []wireRecoveryCode `json:"recoveryCodes,omitempty"`

	// Passkeys are every local account's passkeys with their encrypted
	// credentials. A backup made before gpsu kept them has none.
	Passkeys []wirePasskey `json:"passkeys,omitempty"`

	// PasskeyHandles are every local account's WebAuthn user handle. A
	// backup made before gpsu kept them has none.
	PasskeyHandles []wirePasskeyHandle `json:"passkeyHandles,omitempty"`

	// Preferences are each user's preferences.
	Preferences []wirePreference `json:"preferences"`

	// Settings are every setting.
	Settings []wireSetting `json:"settings"`

	// Themes are every theme an admin added or imported. A backup made
	// before gpsu kept them has none.
	Themes []wireTheme `json:"themes,omitempty"`

	// Dashboards are every dashboard.
	Dashboards []wireDashboard `json:"dashboards"`

	// Tokens are every API token.
	Tokens []wireToken `json:"tokens"`

	// Curves are the curve revisions and states, or nil for a backup made
	// before gpsu kept curves.
	Curves *wireCurves `json:"curves,omitempty"`

	// Inventory is every server, or nil for a backup made before gpsu kept
	// servers.
	Inventory *wireInventory `json:"inventory,omitempty"`

	// Header describes the backup.
	Header Header `json:"header"`
}

// wireCurves are the curve revisions and states in a backup file.
type wireCurves struct {
	// Revisions are every revision with the oldest first.
	Revisions []wireRevision `json:"revisions"`

	// States are every server's state that ever changed.
	States []wireCurveState `json:"states"`
}

// wireInventory is every server in a backup file.
type wireInventory struct {
	// Servers are the servers sorted by name.
	Servers []wireServer `json:"servers"`
}

// wireServer is a server in a backup file. Its password stays sealed.
type wireServer struct {
	// Created is when it was added.
	Created time.Time `json:"created"`

	// Updated is when it last changed.
	Updated time.Time `json:"updated"`

	// Name names it.
	Name string `json:"name"`

	// Settings are its settings as JSON.
	Settings string `json:"settings"`

	// KeyID names the key its password is sealed under, or is "".
	KeyID string `json:"keyId"`

	// CreatedBy is who added it.
	CreatedBy string `json:"createdBy"`

	// UpdatedBy is who last changed it.
	UpdatedBy string `json:"updatedBy"`

	// SealedPassword is its sealed password, or nil for one in Vault.
	SealedPassword []byte `json:"sealedPassword"`
}

// wireRevision is a curve revision in a backup file.
type wireRevision struct {
	// Created is when it was made.
	Created time.Time `json:"created"`

	// Server is the server it is for.
	Server string `json:"server"`

	// Author is who made it.
	Author string `json:"author"`

	// Reason says why it was made.
	Reason string `json:"reason"`

	// Curve is the curve.
	Curve curve.Curve `json:"curve"`

	// ID identifies it.
	ID int64 `json:"id"`
}

// wireCurveState is a server's curve state in a backup file.
type wireCurveState struct {
	// Updated is when it last changed.
	Updated time.Time `json:"updated"`

	// Server is the server.
	Server string `json:"server"`

	// UpdatedBy is who last changed it.
	UpdatedBy string `json:"updatedBy"`

	// RevisionID is the revision it runs, or 0 for the configured curve.
	RevisionID int64 `json:"revisionId"`

	// Pinned keeps the curve as it is.
	Pinned bool `json:"pinned"`

	// Learning lets gpsu propose revisions.
	Learning bool `json:"learning"`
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

// wireAccount is a local account in a backup file. Only its password's
// Argon2id hash is kept.
type wireAccount struct {
	// Created is when it was added.
	Created time.Time `json:"created"`

	// Changed is when its password was last set, or the zero time.
	Changed time.Time `json:"changed"`

	// Subject is its user's subject.
	Subject string `json:"subject"`

	// Username names it.
	Username string `json:"username"`

	// CreatedBy is the admin who added it.
	CreatedBy string `json:"createdBy"`

	// PasswordHash is its password's hash, or "" before setup.
	PasswordHash string `json:"passwordHash"`
}

// wireTOTP is a local account's authenticator app in a backup file.
type wireTOTP struct {
	// Created is when the secret was made.
	Created time.Time `json:"created"`

	// Confirmed is when the user confirmed the app, or the zero time.
	Confirmed time.Time `json:"confirmed"`

	// LastUsed is when a code was last used, or the zero time.
	LastUsed time.Time `json:"lastUsed"`

	// Subject is the account's user.
	Subject string `json:"subject"`

	// KeyID names the seal key that encrypted the secret.
	KeyID string `json:"keyID"` //nolint:tagliatelle // "ID" is an initialism.

	// SealedSecret is the encrypted secret.
	SealedSecret []byte `json:"sealedSecret"`

	// LastStep is the last TOTP step used.
	LastStep uint64 `json:"lastStep"`
}

// wirePasskey is one passkey in a backup file.
type wirePasskey struct {
	// Created is when it was added.
	Created time.Time `json:"created"`

	// LastUsed is when it last signed in, or the zero time.
	LastUsed time.Time `json:"lastUsed"`

	// Subject is the account's user.
	Subject string `json:"subject"`

	// Name is what the user calls it.
	Name string `json:"name"`

	// KeyID names the seal key that encrypted the credential.
	KeyID string `json:"keyID"` //nolint:tagliatelle // "ID" is an initialism.

	// ID is the credential ID.
	ID []byte `json:"id"`

	// SealedCredential is the encrypted credential record.
	SealedCredential []byte `json:"sealedCredential"`
}

// wirePasskeyHandle is one account's WebAuthn user handle in a backup file.
type wirePasskeyHandle struct {
	// Subject is the account's user.
	Subject string `json:"subject"`

	// Handle is the user handle.
	Handle []byte `json:"handle"`
}

// wireRecoveryCode is one unused recovery code's hash in a backup file.
type wireRecoveryCode struct {
	// Created is when it was made.
	Created time.Time `json:"created"`

	// Subject is the account's user.
	Subject string `json:"subject"`

	// Hash is the SHA-256 of the code.
	Hash []byte `json:"hash"`
}

// wireTheme is a theme an admin added or imported, in a backup file.
type wireTheme struct {
	// Created is when it was added.
	Created time.Time `json:"created"`

	// Updated is when it last changed.
	Updated time.Time `json:"updated"`

	// ID names it.
	ID string `json:"id"`

	// Name is what people see.
	Name string `json:"name"`

	// Source is "added" or "imported".
	Source string `json:"source"`

	// Document is the theme as a gpsu theme file.
	Document string `json:"document"`

	// CreatedBy is the admin who added it.
	CreatedBy string `json:"createdBy"`

	// UpdatedBy is the admin who last changed it.
	UpdatedBy string `json:"updatedBy"`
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
		Header:      file.header,
		Users:       convert(state.Users, func(user store.User) wireUser { return wireUser(user) }),
		Accounts:    convert(state.Accounts, func(account store.Account) wireAccount { return wireAccount(account) }),
		TOTPFactors: convert(state.TOTPFactors, func(factor store.TOTPFactor) wireTOTP { return wireTOTP(factor) }),
		RecoveryCodes: convert(state.RecoveryCodes,
			func(code store.RecoveryCode) wireRecoveryCode { return wireRecoveryCode(code) }),
		Passkeys: convert(state.Passkeys, func(passkey store.Passkey) wirePasskey { return wirePasskey(passkey) }),
		PasskeyHandles: convert(state.PasskeyHandles,
			func(handle store.PasskeyHandle) wirePasskeyHandle { return wirePasskeyHandle(handle) }),
		Preferences: convert(state.Preferences, func(p store.Preference) wirePreference { return wirePreference(p) }),
		Settings:    convert(state.Settings, func(setting store.Setting) wireSetting { return wireSetting(setting) }),
		Themes:      convert(state.Themes, func(theme store.Theme) wireTheme { return wireTheme(theme) }),
		Dashboards:  convert(state.Dashboards, func(d store.Dashboard) wireDashboard { return wireDashboard(d) }),
		Tokens:      convert(state.Tokens, func(token store.Token) wireToken { return wireToken(token) }),
		Curves:      nil,
		Inventory:   nil,
	}

	if state.Inventory != nil {
		out.Inventory = &wireInventory{
			Servers: convert(state.Inventory.Servers, func(one store.Server) wireServer { return wireServer(one) }),
		}
	}

	if state.Curves != nil {
		out.Curves = &wireCurves{
			Revisions: make([]wireRevision, 0, len(state.Curves.Revisions)),
			States:    make([]wireCurveState, 0, len(state.Curves.States)),
		}

		for _, revision := range state.Curves.Revisions {
			out.Curves.Revisions = append(out.Curves.Revisions, wireRevision(revision))
		}

		for _, curveState := range state.Curves.States {
			out.Curves.States = append(out.Curves.States, wireCurveState(curveState))
		}
	}

	return out
}

// snapshot converts a file's form to the state it holds.
//
// Returns:
//   - store.Snapshot: the state.
func (w *wire) snapshot() store.Snapshot {
	state := store.Snapshot{
		Users:       convert(w.Users, func(user wireUser) store.User { return store.User(user) }),
		Accounts:    convert(w.Accounts, func(account wireAccount) store.Account { return store.Account(account) }),
		TOTPFactors: convert(w.TOTPFactors, func(factor wireTOTP) store.TOTPFactor { return store.TOTPFactor(factor) }),
		RecoveryCodes: convert(w.RecoveryCodes,
			func(code wireRecoveryCode) store.RecoveryCode { return store.RecoveryCode(code) }),
		Passkeys: convert(w.Passkeys, func(passkey wirePasskey) store.Passkey { return store.Passkey(passkey) }),
		PasskeyHandles: convert(w.PasskeyHandles,
			func(handle wirePasskeyHandle) store.PasskeyHandle { return store.PasskeyHandle(handle) }),
		Preferences: convert(w.Preferences, func(p wirePreference) store.Preference { return store.Preference(p) }),
		Settings:    convert(w.Settings, func(setting wireSetting) store.Setting { return store.Setting(setting) }),
		Themes:      convert(w.Themes, func(theme wireTheme) store.Theme { return store.Theme(theme) }),
		Dashboards:  convert(w.Dashboards, func(d wireDashboard) store.Dashboard { return store.Dashboard(d) }),
		Tokens:      convert(w.Tokens, func(token wireToken) store.Token { return store.Token(token) }),
		Curves:      nil,
		Inventory:   nil,
	}

	if w.Inventory != nil {
		state.Inventory = &store.Inventory{
			Servers: convert(w.Inventory.Servers, func(server wireServer) store.Server { return store.Server(server) }),
		}
	}

	if w.Curves != nil {
		state.Curves = &store.Curves{
			Revisions: make([]store.Revision, 0, len(w.Curves.Revisions)),
			States:    make([]store.CurveState, 0, len(w.Curves.States)),
		}

		for _, revision := range w.Curves.Revisions {
			state.Curves.Revisions = append(state.Curves.Revisions, store.Revision(revision))
		}

		for _, curveState := range w.Curves.States {
			state.Curves.States = append(state.Curves.States, store.CurveState(curveState))
		}
	}

	return state
}

// convert converts each item of a slice.
//
// Parameters:
//   - items: the items.
//   - each: converts one item.
//
// Returns:
//   - []To: the converted items. It is empty, not nil, for no items.
func convert[From, To any](items []From, each func(From) To) []To {
	out := make([]To, 0, len(items))
	for _, item := range items {
		out = append(out, each(item))
	}

	return out
}
