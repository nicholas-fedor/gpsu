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
	// AllowPrivateNetworks lets targets reach private addresses, such as a
	// Gotify server on the local network. It defaults to true. Loopback and
	// link-local addresses are always refused.
	AllowPrivateNetworks *bool `json:"allowPrivateNetworks,omitempty" yaml:"allowPrivateNetworks,omitempty"`

	// Services are the shoutrrr services targets may use, such as gotify.
	// Empty allows every service.
	Services []string `json:"services,omitempty" yaml:"services,omitempty"`

	// Targets are where notifications go.
	Targets []NotificationTarget `json:"targets" yaml:"targets"`
}

// NotificationTarget is one place notifications go.
type NotificationTarget struct {
	// URL is where the target's shoutrrr URL comes from. The URL holds the
	// target's credentials, so it is kept like any other secret.
	URL SecretRef `json:"url" yaml:"url"`

	// Name names the target in logs.
	Name string `json:"name" yaml:"name"`

	// MinSeverity is the least urgent event the target receives: info, the
	// default, warning, or critical.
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
	// URLRef is the target's URL in Vault, which gpsu reads when it starts.
	// It is nil when the URL came from a file.
	URLRef *vault.Ref

	// Target is the target, without its URL when that is in Vault.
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
//   - key: the target's setting, for errors.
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

	url, err := t.URL.read(key+".url", readFile, secrets)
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
