// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"slices"

	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// NotificationSettings say where gpsu sends notifications and what they may
// reach.
type NotificationSettings struct {
	// AllowPrivateNetworks lets targets reach private addresses such as a
	// Gotify server on the local network. It defaults to true. Loopback and
	// link-local addresses are always refused.
	AllowPrivateNetworks *bool `json:"allowPrivateNetworks,omitempty" yaml:"allowPrivateNetworks,omitempty"`

	// Services are the shoutrrr services targets may use such as gotify. Empty
	// allows every service.
	Services []string `json:"services,omitempty" yaml:"services,omitempty"`

	// KeyVault names the key's key in Vault. It takes the place of KeyFile.
	KeyVault *VaultSecret `json:"keyVault,omitempty" yaml:"keyVault,omitempty"`

	// KeyFile is a file holding the key that seals targets set in the web UI.
	// The key is at least 32 random characters. One source is openssl rand
	// -base64 48. Without a key, the web UI cannot add or change targets.
	KeyFile string `json:"keyFile,omitempty" yaml:"keyFile,omitempty"`

	// PreviousKeyFiles are files holding keys that sealed older targets.
	// Targets sealed under one are sealed again under the key when gpsu
	// starts. That way a key can be rotated.
	PreviousKeyFiles []string `json:"previousKeyFiles,omitempty" yaml:"previousKeyFiles,omitempty"`

	// PreviousKeyVault names previous keys in Vault. It adds to
	// PreviousKeyFiles.
	PreviousKeyVault []VaultSecret `json:"previousKeyVault,omitempty" yaml:"previousKeyVault,omitempty"`

	// Targets are where notifications go.
	Targets []NotificationTarget `json:"targets" yaml:"targets"`
}

// NotificationTarget is one place notifications go.
type NotificationTarget struct {
	// URLVault names the target's shoutrrr URL's key in Vault. It takes the
	// place of URLFile.
	URLVault *VaultSecret `json:"urlVault,omitempty" yaml:"urlVault,omitempty"`

	// URLFile is a file holding the target's shoutrrr URL. The URL holds the
	// target's credentials. It is kept like any other secret.
	URLFile string `json:"urlFile,omitempty" yaml:"urlFile,omitempty"`

	// Name names the target in logs.
	Name string `json:"name" yaml:"name"`

	// MinSeverity is the least urgent event the target receives. It is info,
	// warning, or critical. The default is info.
	MinSeverity string `json:"minSeverity,omitempty" yaml:"minSeverity,omitempty"`
}

// Notifications are the resolved notification settings.
type Notifications struct {
	// Targets are where notifications go.
	Targets []Notification

	// Keys seal targets set in the web UI. The current one comes first.
	// Without any, the web UI cannot change targets.
	Keys []Secret

	// Policy limits where targets may send.
	Policy notify.Policy
}

// Notification is one resolved target.
type Notification struct {
	// URLRef is the target's URL in Vault. gpsu reads it when it starts. It is
	// nil when the URL came from a file.
	URLRef *vault.Ref

	// Target is the target. It has no URL when the URL is in Vault.
	Target notify.Target
}

// Secret is a resolved secret. It holds its value read from a file or its key
// in Vault. gpsu reads a key in Vault when it starts.
type Secret struct {
	// Ref is the secret's key in Vault, or nil when its value came from a
	// file.
	Ref *vault.Ref

	// Value is the secret, or "" until it is read from Vault.
	Value secret.Secret
}

// Notification setting errors.
var (
	// errDuplicateTarget reports two targets with the same name.
	errDuplicateTarget = errors.New("target name is used twice")

	// errNoKey reports previous keys without a current one.
	errNoKey = errors.New("previous keys need a key")
)

// Resolve validates the notification settings and reads each target's URL
// from its file. A URL in Vault is left for gpsu to read when it starts.
//
// Parameters:
//   - readFile: reads the URL files.
//   - secrets: the vault block, or nil when there is none.
//
// Returns:
//   - *Notifications: the settings, or nil when s is nil.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *NotificationSettings) Resolve(readFile ReadFile, secrets *vault.Config) (*Notifications, error) {
	if s == nil {
		return nil, nil //nolint:nilnil // No notifications block is configured, and that is not a failure.
	}

	policy := notify.Policy{Services: s.Services, AllowPrivate: true, AllowLoopback: false}
	if s.AllowPrivateNetworks != nil {
		policy.AllowPrivate = *s.AllowPrivateNetworks
	}

	keys, err := s.keys(readFile, secrets)
	if err != nil {
		return nil, err
	}

	resolved := &Notifications{Targets: make([]Notification, 0, len(s.Targets)), Keys: keys, Policy: policy}
	names := make([]string, 0, len(s.Targets))

	for i, target := range s.Targets {
		key := fmt.Sprintf("notifications.targets[%d]", i)

		if target.Name == "" || slices.Contains(names, target.Name) {
			return nil, fmt.Errorf("%w: %s: %w %q", ErrInvalidSetting, key, errDuplicateTarget, target.Name)
		}

		names = append(names, target.Name)

		notification, err := target.resolve(key, readFile, secrets, policy)
		if err != nil {
			return nil, err
		}

		resolved.Targets = append(resolved.Targets, notification)
	}

	return resolved, nil
}

// keyRefs names the key and the previous keys. The key comes first.
//
// Returns:
//   - []secretRef: the references. The first is the key, set or not.
func (s *NotificationSettings) keyRefs() []secretRef {
	refs := make([]secretRef, 0, 1+len(s.PreviousKeyFiles)+len(s.PreviousKeyVault))

	refs = append(refs, newSecretRef("notifications.key", s.KeyFile, s.KeyVault))

	for i, file := range s.PreviousKeyFiles {
		setting := fmt.Sprintf("notifications.previousKeyFiles[%d]", i)

		refs = append(refs, secretRef{vault: nil, file: file, fileSetting: setting, vaultSetting: setting})
	}

	for i := range s.PreviousKeyVault {
		setting := fmt.Sprintf("notifications.previousKeyVault[%d]", i)

		refs = append(refs, secretRef{
			vault: &s.PreviousKeyVault[i], file: "", fileSetting: setting, vaultSetting: setting,
		})
	}

	return refs
}

// keys resolves the key and the previous keys. A key from a file must be
// long enough to seal with.
//
// Parameters:
//   - readFile: reads the key files.
//   - secrets: the vault block, or nil when there is none.
//
// Returns:
//   - []Secret: the keys with the current one first, or nil without a key.
//   - error: [ErrInvalidSetting] for previous keys without a key or for a key
//     that cannot be read or is too short.
func (s *NotificationSettings) keys(readFile ReadFile, secrets *vault.Config) ([]Secret, error) {
	refs := s.keyRefs()
	if !refs[0].set() {
		if len(refs) > 1 {
			return nil, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, refs[1].setting(), errNoKey)
		}

		return nil, nil
	}

	keys := make([]Secret, 0, len(refs))

	for _, ref := range refs {
		key, err := ref.read(readFile, secrets)
		if err != nil {
			return nil, err
		}

		if key.ref == nil {
			_, err = seal.NewKey(key.value)
			if err != nil {
				return nil, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, ref.setting(), err)
			}
		}

		keys = append(keys, Secret{Ref: key.ref, Value: key.value})
	}

	return keys, nil
}

// resolve validates one target and reads its URL from its file.
//
// Parameters:
//   - key: the target's setting that errors name.
//   - readFile: reads the URL file.
//   - secrets: the vault block, or nil when there is none.
//   - policy: where targets may send.
//
// Returns:
//   - Notification: the target.
//   - error: [ErrInvalidSetting] describing the first problem.
func (t NotificationTarget) resolve(
	key string, readFile ReadFile, secrets *vault.Config, policy notify.Policy,
) (Notification, error) {
	minimum := notify.SeverityInfo

	if t.MinSeverity != "" {
		var err error

		minimum, err = notify.ParseSeverity(t.MinSeverity)
		if err != nil {
			return Notification{}, fmt.Errorf("%w: %s.minSeverity: %w", ErrInvalidSetting, key, err)
		}
	}

	url, err := newSecretRef(key+".url", t.URLFile, t.URLVault).read(readFile, secrets)
	if err != nil {
		return Notification{}, err
	}

	target := notify.Target{URL: url.value, Name: t.Name, MinSeverity: minimum}

	if url.ref == nil {
		err = notify.Validate(target, policy)
		if err != nil {
			return Notification{}, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, key, err)
		}
	}

	return Notification{URLRef: url.ref, Target: target}, nil
}
