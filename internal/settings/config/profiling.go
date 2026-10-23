// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
)

// Profiling serves the pprof profiler to diagnose gpsu itself. Both ways stay
// off unless set.
type Profiling struct {
	// Listen serves pprof on a listener of its own at this address. One
	// example is "127.0.0.1:6060". It has no sign-in. It must never be
	// reachable beyond the host. Empty serves none.
	Listen string `json:"listen" yaml:"listen"`

	// API serves pprof to admins under /api/v1/debug/pprof. It needs the api
	// block.
	API bool `json:"api" yaml:"api"`
}

// errProfilingAPI reports pprof asked of an API that is not configured.
var errProfilingAPI = errors.New("profiling.api needs the api block")

// Resolve validates where pprof is served.
//
// Parameters:
//   - api: the API, or nil when none is configured.
//
// Returns:
//   - Profiling: the settings.
//   - error: [ErrInvalidSetting] for pprof under an API that is not
//     configured.
func (p Profiling) Resolve(api *API) (Profiling, error) {
	if p.API && api == nil {
		return Profiling{}, fmt.Errorf("%w: %w", ErrInvalidSetting, errProfilingAPI)
	}

	return p, nil
}
