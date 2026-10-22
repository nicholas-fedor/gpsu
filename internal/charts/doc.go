// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package charts serves the readings a chart draws.
//
// Every stored series can be charted, as long as the caller's role has the
// capability its metric needs. A request names its series, a time range, and
// about how many points it wants. The range is cut to what the role may look
// back on. The step between points follows from the range and the points.
// Points come from raw readings while the step is shorter than five minutes
// and the readings are still kept. Otherwise they come from five-minute
// summaries. Each point carries the minimum, average, and maximum of what it
// covers. A chart can therefore draw a line or a band from the same answer.
package charts
