// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package charts serves the readings a chart draws.
//
// Every stored series can be charted, as long as the caller's role has the
// capability its metric needs. A request names its series, a time range, and
// about how many points it wants. The range is cut to what the role may look
// back on, and the step between points follows from the range and the points:
// raw readings while the step is shorter than five minutes and the readings
// are still kept, and five-minute summaries otherwise. Each point carries the
// minimum, average, and maximum of what it covers, so a chart can draw a line
// or a band from the same answer.
package charts
