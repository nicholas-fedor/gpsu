// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

// Profiling serves the pprof profiler to diagnose gpsu itself. Both ways stay
// off unless set.
type Profiling struct {
	// Listen serves pprof on a listener of its own at this address. One
	// example is "127.0.0.1:6060". It has no sign-in. It must never be
	// reachable beyond the host. Empty serves none.
	Listen string

	// API serves pprof to admins under /api/v1/debug/pprof.
	API bool
}
