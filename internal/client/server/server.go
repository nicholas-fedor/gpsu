// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// Servers manages the servers a running gpsu controls. [Service] implements
// it. The server command takes it. The command can then be tested with a
// fake.
type Servers interface {
	// Add adds a server.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//   - name: the server's name.
	//   - edits: its settings.
	//
	// Returns:
	//   - rest.ServerSettings: the server added.
	//   - error: a file that is not a server, a password not read, or a
	//     change gpsu refuses.
	Add(ctx context.Context, cfg client.Config, name string, edits *Edits) (rest.ServerSettings, error)

	// Edit changes a server's settings.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//   - name: the server's name.
	//   - edits: what changes.
	//
	// Returns:
	//   - rest.ServerSettings: the server changed.
	//   - error: a file that is not a server, a password not read, or a
	//     change gpsu refuses.
	Edit(ctx context.Context, cfg client.Config, name string, edits *Edits) (rest.ServerSettings, error)

	// List reads every server.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//
	// Returns:
	//   - []rest.ServerSettings: the servers.
	//   - error: a failed request.
	List(ctx context.Context, cfg client.Config) ([]rest.ServerSettings, error)

	// Remove hands a server's fans back to the iDRAC and removes it.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//   - name: the server's name.
	//
	// Returns:
	//   - error: a change gpsu refuses.
	Remove(ctx context.Context, cfg client.Config, name string) error

	// Show reads one server.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//   - name: the server's name.
	//
	// Returns:
	//   - rest.ServerSettings: the server.
	//   - error: a failed request.
	Show(ctx context.Context, cfg client.Config, name string) (rest.ServerSettings, error)

	// Test reads a running server's BMC.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//   - name: the server's name.
	//
	// Returns:
	//   - rest.ServerCheck: what the BMC reported.
	//   - error: a failed request or a BMC gpsu could not read.
	Test(ctx context.Context, cfg client.Config, name string) (rest.ServerCheck, error)
}

// Passwords reads a BMC password the user types or pipes in.
type Passwords interface {
	// Read reads a password.
	//
	// Returns:
	//   - secret.Secret: the password.
	//   - error: a failed read, or two typed passwords that differ.
	Read() (secret.Secret, error)
}

// Service manages servers over the API.
type Service struct {
	// http sends the requests.
	http *http.Client

	// passwords reads the BMC passwords.
	passwords Passwords
}

// settingsPath is where the API keeps the servers' settings.
const settingsPath = "/settings/servers"

var _ Servers = (*Service)(nil)

// New returns a service.
//
// Parameters:
//   - httpClient: sends the requests, or nil for the client's default.
//   - passwords: reads the BMC passwords.
//
// Returns:
//   - *Service: the service.
func New(httpClient *http.Client, passwords Passwords) *Service {
	return &Service{http: httpClient, passwords: passwords}
}

// Add adds a server. Without a key in Vault, it reads the password the user
// types or pipes in. gpsu seals it.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//   - name: the server's name.
//   - edits: its settings.
//
// Returns:
//   - rest.ServerSettings: the server added.
//   - error: a password not read, or a change gpsu refuses.
func (s *Service) Add(
	ctx context.Context, cfg client.Config, name string, edits *Edits,
) (rest.ServerSettings, error) {
	var settings config.Server

	edits.apply(&settings, name)

	change := rest.ServerChange{Password: "", Settings: settings}

	var err error

	if settings.PasswordVault == nil {
		change.Password, err = s.password()
		if err != nil {
			return rest.ServerSettings{}, err
		}
	}

	var added rest.ServerSettings

	err = client.New(cfg, s.http).Do(ctx, http.MethodPost, settingsPath, change, &added)
	if err != nil {
		return rest.ServerSettings{}, fmt.Errorf("add the server: %w", err)
	}

	return added, nil
}

// Edit changes a server's settings. It starts from the server's current
// settings and changes what the edits name. It reads a new password only
// when asked.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//   - name: the server's name.
//   - edits: what changes.
//
// Returns:
//   - rest.ServerSettings: the server changed.
//   - error: a password not read, or a change gpsu refuses.
func (s *Service) Edit(
	ctx context.Context, cfg client.Config, name string, edits *Edits,
) (rest.ServerSettings, error) {
	current, err := s.Show(ctx, cfg, name)
	if err != nil {
		return rest.ServerSettings{}, err
	}

	settings := current.Settings
	edits.apply(&settings, name)

	change := rest.ServerChange{Password: "", Settings: settings}

	if edits.NewPassword {
		change.Password, err = s.password()
		if err != nil {
			return rest.ServerSettings{}, err
		}
	}

	var changed rest.ServerSettings

	err = client.New(cfg, s.http).Do(ctx, http.MethodPut, serverPath(name), change, &changed)
	if err != nil {
		return rest.ServerSettings{}, fmt.Errorf("change the server: %w", err)
	}

	return changed, nil
}

// List reads every server.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//
// Returns:
//   - []rest.ServerSettings: the servers.
//   - error: a failed request.
func (s *Service) List(ctx context.Context, cfg client.Config) ([]rest.ServerSettings, error) {
	var servers []rest.ServerSettings

	err := client.New(cfg, s.http).Do(ctx, http.MethodGet, settingsPath, nil, &servers)
	if err != nil {
		return nil, fmt.Errorf("list the servers: %w", err)
	}

	return servers, nil
}

// Remove hands a server's fans back to the iDRAC and removes it.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//   - name: the server's name.
//
// Returns:
//   - error: a change gpsu refuses.
func (s *Service) Remove(ctx context.Context, cfg client.Config, name string) error {
	err := client.New(cfg, s.http).Do(ctx, http.MethodDelete, serverPath(name), nil, nil)
	if err != nil {
		return fmt.Errorf("remove the server: %w", err)
	}

	return nil
}

// Show reads one server.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//   - name: the server's name.
//
// Returns:
//   - rest.ServerSettings: the server.
//   - error: a failed request.
func (s *Service) Show(ctx context.Context, cfg client.Config, name string) (rest.ServerSettings, error) {
	var shown rest.ServerSettings

	err := client.New(cfg, s.http).Do(ctx, http.MethodGet, serverPath(name), nil, &shown)
	if err != nil {
		return rest.ServerSettings{}, fmt.Errorf("read the server: %w", err)
	}

	return shown, nil
}

// Test reads a running server's BMC.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//   - name: the server's name.
//
// Returns:
//   - rest.ServerCheck: what the BMC reported.
//   - error: a failed request or a BMC gpsu could not read.
func (s *Service) Test(ctx context.Context, cfg client.Config, name string) (rest.ServerCheck, error) {
	var check rest.ServerCheck

	err := client.New(cfg, s.http).Do(ctx, http.MethodPost, serverPath(name)+"/test", nil, &check)
	if err != nil {
		return rest.ServerCheck{}, fmt.Errorf("test the server: %w", err)
	}

	return check, nil
}

// password reads the BMC password.
//
// Returns:
//   - string: the password for the request body.
//   - error: a failed read.
func (s *Service) password() (string, error) {
	typed, err := s.passwords.Read()
	if err != nil {
		return "", fmt.Errorf("read the BMC password: %w", err)
	}

	return typed.Reveal(), nil
}

// serverPath returns the path of one server's settings.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - string: the path.
func serverPath(name string) string {
	return settingsPath + "/" + url.PathEscape(name)
}
