// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// Report is each server a gpsu server controls as of one moment.
type Report struct {
	// At is when the report was read.
	At time.Time

	// Servers are the servers and their latest samples.
	Servers []rest.ServerStatus
}

// Reporter reads a gpsu server's servers. [Service] implements it. The
// status command takes it. The command can then be tested with a fake.
type Reporter interface {
	// Report reads every server's latest sample.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the server and the token.
	//
	// Returns:
	//   - Report: the servers.
	//   - error: a failed request.
	Report(ctx context.Context, cfg client.Config) (Report, error)
}

// Service reads servers over the API.
type Service struct {
	// http sends the requests.
	http *http.Client

	// now returns the current time.
	now func() time.Time
}

var _ Reporter = (*Service)(nil)

// New returns a service.
//
// Parameters:
//   - httpClient: sends the requests, or nil for the client's default.
//
// Returns:
//   - *Service: the service.
func New(httpClient *http.Client) *Service {
	return &Service{http: httpClient, now: time.Now}
}

// Report reads every server's latest sample.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the server and the token.
//
// Returns:
//   - Report: the servers.
//   - error: a failed request.
func (s *Service) Report(ctx context.Context, cfg client.Config) (Report, error) {
	var servers []rest.ServerStatus

	err := client.New(cfg, s.http).Do(ctx, http.MethodGet, "/servers", nil, &servers)
	if err != nil {
		return Report{}, fmt.Errorf("read the servers: %w", err)
	}

	return Report{At: s.now(), Servers: servers}, nil
}
