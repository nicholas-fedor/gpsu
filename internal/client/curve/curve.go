// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package curve

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/nicholas-fedor/gpsu/internal/client"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// Curves reads and changes a server's curve. [Service] implements it. The
// curve command takes it. The command can then be tested with a fake.
type Curves interface {
	// Import saves a YAML file's curve as a new revision and runs it.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//   - server: the server's name.
	//   - path: the file.
	//   - reason: why the curve changes.
	//
	// Returns:
	//   - rest.CurveRevision: the revision.
	//   - error: a file that is not a curve, or a change gpsu refuses.
	Import(ctx context.Context, cfg client.Config, server, path, reason string) (rest.CurveRevision, error)

	// Learn lets gpsu propose revisions from a server's readings.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: a change gpsu refuses.
	Learn(ctx context.Context, cfg client.Config, server string) error

	// Pin keeps a server's curve as it is.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: a change gpsu refuses.
	Pin(ctx context.Context, cfg client.Config, server string) error

	// Rollback runs an earlier revision or the configured curve.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//   - server: the server's name.
	//   - revision: the revision, or 0 for the configured curve.
	//
	// Returns:
	//   - error: a change gpsu refuses.
	Rollback(ctx context.Context, cfg client.Config, server string, revision int64) error

	// Show reads a server's curve and its history.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//   - server: the server's name.
	//
	// Returns:
	//   - rest.CurveView: the curve and its history.
	//   - error: a failed request.
	Show(ctx context.Context, cfg client.Config, server string) (rest.CurveView, error)

	// Unlearn stops gpsu from proposing revisions for a server.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: a change gpsu refuses.
	Unlearn(ctx context.Context, cfg client.Config, server string) error

	// Unpin lets learning propose revisions again.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - cfg: the gpsu server and the token.
	//   - server: the server's name.
	//
	// Returns:
	//   - error: a change gpsu refuses.
	Unpin(ctx context.Context, cfg client.Config, server string) error
}

// ReadFile reads a whole file like [os.ReadFile] does.
type ReadFile = func(name string) ([]byte, error)

// Service reads and changes curves over the API.
type Service struct {
	// http sends the requests.
	http *http.Client

	// readFile reads the files to import.
	readFile ReadFile
}

// file is a curve as a YAML file holds it. It is the policy's curve key of
// the configuration file.
type file struct {
	// Curve is the curve.
	Curve curve.Curve `yaml:"curve"`
}

var _ Curves = (*Service)(nil)

// New returns a service.
//
// Parameters:
//   - httpClient: sends the requests, or nil for the client's default.
//   - readFile: reads the files to import.
//
// Returns:
//   - *Service: the service.
func New(httpClient *http.Client, readFile ReadFile) *Service {
	return &Service{http: httpClient, readFile: readFile}
}

// Import saves a YAML file's curve as a new revision and runs it.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//   - server: the server's name.
//   - path: the file.
//   - reason: why the curve changes.
//
// Returns:
//   - rest.CurveRevision: the revision.
//   - error: a file that is not a curve, or a change gpsu refuses.
func (s *Service) Import(
	ctx context.Context, cfg client.Config, server, path, reason string,
) (rest.CurveRevision, error) {
	data, err := s.readFile(path)
	if err != nil {
		return rest.CurveRevision{}, fmt.Errorf("read %s: %w", path, err)
	}

	var read file

	err = util.DecodeYAML(data, &read)
	if err != nil {
		return rest.CurveRevision{}, fmt.Errorf("%s is not a curve: %w", path, err)
	}

	var revision rest.CurveRevision

	err = client.New(cfg, s.http).Do(ctx, http.MethodPut, curvePath(server),
		rest.CurveSave{Reason: reason, Curve: read.Curve}, &revision)
	if err != nil {
		return rest.CurveRevision{}, fmt.Errorf("save the curve: %w", err)
	}

	return revision, nil
}

// Learn lets gpsu propose revisions from a server's readings.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//   - server: the server's name.
//
// Returns:
//   - error: a change gpsu refuses.
func (s *Service) Learn(ctx context.Context, cfg client.Config, server string) error {
	err := client.New(cfg, s.http).Do(ctx, http.MethodPut, curvePath(server)+"/learning", nil, nil)
	if err != nil {
		return fmt.Errorf("turn learning on: %w", err)
	}

	return nil
}

// Pin keeps a server's curve as it is.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//   - server: the server's name.
//
// Returns:
//   - error: a change gpsu refuses.
func (s *Service) Pin(ctx context.Context, cfg client.Config, server string) error {
	err := client.New(cfg, s.http).Do(ctx, http.MethodPut, curvePath(server)+"/pin", nil, nil)
	if err != nil {
		return fmt.Errorf("pin the curve: %w", err)
	}

	return nil
}

// Rollback runs an earlier revision or the configured curve.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//   - server: the server's name.
//   - revision: the revision, or 0 for the configured curve.
//
// Returns:
//   - error: a change gpsu refuses.
func (s *Service) Rollback(ctx context.Context, cfg client.Config, server string, revision int64) error {
	err := client.New(cfg, s.http).Do(ctx, http.MethodPost, curvePath(server)+"/rollback",
		rest.CurveRollback{Revision: revision}, nil)
	if err != nil {
		return fmt.Errorf("roll back the curve: %w", err)
	}

	return nil
}

// Show reads a server's curve and its history.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//   - server: the server's name.
//
// Returns:
//   - rest.CurveView: the curve and its history.
//   - error: a failed request.
func (s *Service) Show(ctx context.Context, cfg client.Config, server string) (rest.CurveView, error) {
	var view rest.CurveView

	err := client.New(cfg, s.http).Do(ctx, http.MethodGet, curvePath(server), nil, &view)
	if err != nil {
		return rest.CurveView{}, fmt.Errorf("read the curve: %w", err)
	}

	return view, nil
}

// Unlearn stops gpsu from proposing revisions for a server.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//   - server: the server's name.
//
// Returns:
//   - error: a change gpsu refuses.
func (s *Service) Unlearn(ctx context.Context, cfg client.Config, server string) error {
	err := client.New(cfg, s.http).Do(ctx, http.MethodDelete, curvePath(server)+"/learning", nil, nil)
	if err != nil {
		return fmt.Errorf("turn learning off: %w", err)
	}

	return nil
}

// Unpin lets learning propose revisions again.
//
// Parameters:
//   - ctx: cancellation.
//   - cfg: the gpsu server and the token.
//   - server: the server's name.
//
// Returns:
//   - error: a change gpsu refuses.
func (s *Service) Unpin(ctx context.Context, cfg client.Config, server string) error {
	err := client.New(cfg, s.http).Do(ctx, http.MethodDelete, curvePath(server)+"/pin", nil, nil)
	if err != nil {
		return fmt.Errorf("unpin the curve: %w", err)
	}

	return nil
}

// curvePath is a server's curve's path under /api/v1.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - string: the path.
func curvePath(server string) string {
	return "/servers/" + url.PathEscape(server) + "/curve"
}
