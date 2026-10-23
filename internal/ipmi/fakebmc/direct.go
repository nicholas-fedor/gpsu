// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package fakebmc

import (
	"context"
	"errors"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// ErrDropped is the error [Server.Send] returns for a request [Server.Drop]
// discards. It stands in for a lost packet.
var ErrDropped = errors.New("fakebmc: request dropped")

var _ ipmi.Sender = (*Server)(nil)

// Send answers a request in process the way an administrator session would. It
// uses the same sensors, SDR repository, Dell state, and handler as the
// network path.
//
// Parameters:
//   - ctx: unused.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response.
//   - error: [ErrDropped] while [Server.Drop] is discarding requests.
func (s *Server) Send(_ context.Context, req ipmi.Request) (ipmi.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.drop > 0 {
		s.drop--

		return ipmi.Response{}, ErrDropped
	}

	if req.NetFn == ipmi.NetFnOEM {
		return s.dell(req, ipmi.PrivilegeAdministrator), nil
	}

	if resp, ok := s.builtin(req); ok {
		return resp, nil
	}

	s.handled = append(s.handled, req)

	return s.cfg.Handler(req, ipmi.PrivilegeAdministrator), nil
}
