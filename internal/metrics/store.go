// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// StoreWriter tells how storing samples and maintaining the database went.
type StoreWriter interface {
	// Dropped returns how many samples found the write queue full.
	//
	// Returns:
	//   - uint64: the count.
	Dropped() uint64

	// Failed returns how many samples a failed write lost.
	//
	// Returns:
	//   - uint64: the count.
	Failed() uint64

	// LastMaintenance returns when a maintenance pass last succeeded.
	//
	// Returns:
	//   - time.Time: the time, or the Unix epoch when none has succeeded yet.
	LastMaintenance() time.Time

	// MaintenanceFailures returns how many maintenance passes failed.
	//
	// Returns:
	//   - uint64: the count.
	MaintenanceFailures() uint64
}

// subsystemStore follows the namespace in the name of each store metric.
const subsystemStore = "store"

// RegisterStore registers the store's metrics. Each scrape reads them from the
// writer.
//
// Parameters:
//   - registerer: where to register the metrics.
//   - writer: the store's writer.
func RegisterStore(registerer prometheus.Registerer, writer StoreWriter) {
	counter := func(name, help string, count func() uint64) prometheus.Collector {
		return prometheus.NewCounterFunc(prometheus.CounterOpts{
			Namespace: namespace, Subsystem: subsystemStore, Name: name, Help: help, Unit: "", ConstLabels: nil,
		}, func() float64 { return float64(count()) })
	}

	registerer.MustRegister(
		counter("dropped_samples_total", "Samples not stored because the write queue was full.", writer.Dropped),
		counter("failed_samples_total", "Samples lost to a failed write.", writer.Failed),
		counter("maintenance_failures_total", "Hourly maintenance passes that failed.", writer.MaintenanceFailures),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Namespace: namespace, Subsystem: subsystemStore, Name: "last_maintenance_success_timestamp_seconds",
			Help: "When hourly maintenance last succeeded, or 0 before the first success since the start.",
			Unit: "", ConstLabels: nil,
		}, func() float64 { return float64(writer.LastMaintenance().Unix()) }),
	)
}
