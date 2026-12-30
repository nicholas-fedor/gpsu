// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package metrics exports what the controllers see and do as Prometheus
// metrics. It also exports how storing their samples goes.
//
// [Recorder] receives every control tick's sample and keeps one series per
// server, sensor, and fan. Label values come only from configuration, sensor
// records, and fixed sets such as modes and reasons. Error strings never become
// labels.
package metrics
