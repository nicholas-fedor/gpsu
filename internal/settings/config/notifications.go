// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"slices"

	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// NotificationSettings say where gpsu sends notifications and what they may
// reach.
type NotificationSettings struct {
	// AllowPrivateNetworks lets targets reach private addresses such as a
	// self-hosted service on the local network. It defaults to true. Loopback and
	// link-local addresses are always refused.
	AllowPrivateNetworks *bool `json:"allowPrivateNetworks,omitempty" yaml:"allowPrivateNetworks,omitempty"`

	// Services are the shoutrrr services targets may use by URL scheme. Empty
	// allows every service.
	Services []string `json:"services,omitempty" yaml:"services,omitempty"`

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

// Notification setting errors.
var (
	// errDuplicateTarget reports two targets with the same name.
	errDuplicateTarget = errors.New("target name is used twice")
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

	resolved := &Notifications{Targets: make([]Notification, 0, len(s.Targets)), Policy: policy}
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
