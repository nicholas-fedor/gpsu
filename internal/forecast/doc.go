// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package forecast finds load that starts at the same time each day in a
// server's power history. Scheduled jobs are the usual cause. Fan control
// uses a forecast to ramp the fans shortly before such load starts. The
// heatsinks then begin cooler, and the CPUs peak lower.
//
// [Find] looks for rises in power and keeps the times of day at which they
// recur. [Service] runs it for each server that anticipates load and hands
// each controller its forecast.
package forecast
