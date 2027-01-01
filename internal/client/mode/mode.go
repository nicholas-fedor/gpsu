// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package mode

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// Mode is who should control a server's fans.
type Mode string

// Request asks to change who controls the fans.
type Request struct {
	// Server is the server, or "" for every server.
	Server string

	// Mode is who should control the fans.
	Mode Mode

	// Percent is the fixed speed.
	Percent float64

	// For is how long the override lasts, or 0 for the default.
	For time.Duration
}

// Result is what changed.
type Result struct {
	// Until is when the override ends, or the zero time for none.
	Until time.Time

	// Server is the server, or "" for every server.
	Server string

	// Mode is who controls the fans now.
	Mode Mode

	// Percent is the fixed speed.
	Percent float64

	// For is how long handing every server off lasts.
	For time.Duration
}

// Changer changes who controls the fans. [Service] implements it. The mode
// command takes it. The command can then be tested with a fake.
type Changer interface {
	// Change changes who controls a server's fans or every server's.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//   - request: the change.
	//
	// Returns:
	//   - Result: what changed.
	//   - error: a change gpsu refuses, or a failed request.
	Change(ctx context.Context, cfg client.Config, request Request) (Result, error)
}

// Service changes modes over the API.
type Service struct {
	// http sends the requests.
	http *http.Client
}

// Modes.
const (
	// ModeIDRAC hands the fans to the iDRAC.
	ModeIDRAC Mode = "idrac"

	// ModeFixed holds a fixed speed.
	ModeFixed Mode = "fixed"

	// ModeCurve ends the override. The curve then sets the speed.
	ModeCurve Mode = "curve"
)

var _ Changer = (*Service)(nil)

// New returns a service.
//
// Parameters:
//   - httpClient: sends the requests, or nil for the client's default.
//
// Returns:
//   - *Service: the service.
func New(httpClient *http.Client) *Service {
	return &Service{http: httpClient}
}

// Change changes who controls a server's fans or every server's.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//   - request: the change.
//
// Returns:
//   - Result: what changed.
//   - error: a change gpsu refuses, or a failed request.
func (s *Service) Change(ctx context.Context, cfg client.Config, request Request) (Result, error) {
	api := client.New(cfg, s.http)

	switch {
	case request.Server == "":
		return handAll(ctx, api)
	case request.Mode == ModeCurve:
		err := api.Do(ctx, http.MethodDelete, overridePath(request.Server), nil, nil)
		if err != nil {
			return Result{}, fmt.Errorf("end the override: %w", err)
		}

		return Result{Until: time.Time{}, Server: request.Server, Mode: ModeCurve, Percent: 0, For: 0}, nil
	default:
		return override(ctx, api, &request)
	}
}

// choices reads the override choices.
//
// Parameters:
//   - ctx: cancellation.
//   - api: the API.
//
// Returns:
//   - rest.OverrideChoices: the choices.
//   - error: a failed request.
func choices(ctx context.Context, api *client.Client) (rest.OverrideChoices, error) {
	var read rest.OverrideChoices

	err := api.Do(ctx, http.MethodGet, "/overrides", nil, &read)
	if err != nil {
		return rest.OverrideChoices{}, fmt.Errorf("read the override choices: %w", err)
	}

	return read, nil
}

// handAll hands every server to the iDRAC.
//
// Parameters:
//   - ctx: cancellation.
//   - api: the API.
//
// Returns:
//   - Result: what changed.
//   - error: a failed request.
func handAll(ctx context.Context, api *client.Client) (Result, error) {
	read, err := choices(ctx, api)
	if err != nil {
		return Result{}, err
	}

	lasts, err := time.ParseDuration(read.HandAll)
	if err != nil {
		return Result{}, fmt.Errorf("%w: hand off all duration %q", client.ErrRefused, read.HandAll)
	}

	err = api.Do(ctx, http.MethodPost, "/servers/hand-all", nil, nil)
	if err != nil {
		return Result{}, fmt.Errorf("hand off every server's fans to the iDRAC: %w", err)
	}

	return Result{Until: time.Time{}, Server: "", Mode: ModeIDRAC, Percent: 0, For: lasts}, nil
}

// override sets an override. Without a duration, it lasts as long as an
// override form starts with.
//
// Parameters:
//   - ctx: cancellation.
//   - api: the API.
//   - request: the change.
//
// Returns:
//   - Result: what changed.
//   - error: an override gpsu refuses, or a failed request.
func override(ctx context.Context, api *client.Client, request *Request) (Result, error) {
	lasts := request.For.String()

	if request.For == 0 {
		read, err := choices(ctx, api)
		if err != nil {
			return Result{}, err
		}

		lasts = read.Start
	}

	body := rest.OverrideRequest{Kind: control.OverrideFixed, Duration: lasts, Percent: request.Percent}
	if request.Mode == ModeIDRAC {
		body.Kind, body.Percent = control.OverrideAuto, 0
	}

	var set control.Override

	err := api.Do(ctx, http.MethodPut, overridePath(request.Server), body, &set)
	if err != nil {
		return Result{}, fmt.Errorf("set the override: %w", err)
	}

	return Result{Until: set.Expires, Server: request.Server, Mode: request.Mode, Percent: set.Percent, For: 0}, nil
}

// overridePath is a server's override's path under /api/v1.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - string: the path.
func overridePath(server string) string {
	return "/servers/" + url.PathEscape(server) + "/override"
}
