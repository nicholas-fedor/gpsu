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

		return ipmi.Response{Data: nil, GUID: s.cfg.GUID, Code: 0}, ErrDropped
	}

	resp, ok := s.builtin(req)

	switch {
	case req.NetFn == ipmi.NetFnOEM:
		resp = s.dell(req, ipmi.PrivilegeAdministrator)
	case !ok:
		s.handled = append(s.handled, req)
		resp = s.cfg.Handler(req, ipmi.PrivilegeAdministrator)
	default:
	}

	resp.GUID = s.cfg.GUID

	return resp, nil
}
