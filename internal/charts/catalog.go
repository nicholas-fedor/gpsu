// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package charts

import (
	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Unit is what a series' values measure.
type Unit string

// Category groups metrics in the metric picker.
type Category string

// SeriesInfo describes one chartable series.
type SeriesInfo struct {
	// Server is the server's name.
	Server string `json:"server"`

	// Metric is what the series measures.
	Metric store.Metric `json:"metric"`

	// Key tells apart a metric's series such as a sensor number. It may be
	// "".
	Key string `json:"key"`

	// Label is the sensor's name, or "" for a value of the whole server.
	Label string `json:"label"`

	// Unit is what its values measure.
	Unit Unit `json:"unit"`

	// Category groups it in the metric picker.
	Category Category `json:"category"`

	// ID identifies it.
	ID int64 `json:"id"`
}

// metricInfo is what gpsu knows about a metric.
type metricInfo struct {
	// unit is what its values measure.
	unit Unit

	// category groups it.
	category Category

	// capability is what a role needs to chart it.
	capability access.Capability
}

// Units.
const (
	// UnitCelsius is degrees Celsius.
	UnitCelsius Unit = "celsius"

	// UnitRPM is revolutions per minute.
	UnitRPM Unit = "rpm"

	// UnitPercent is percent.
	UnitPercent Unit = "percent"

	// UnitWatts is watts.
	UnitWatts Unit = "watts"

	// UnitSeconds is seconds.
	UnitSeconds Unit = "seconds"
)

// Categories follow the order the metric picker shows them.
const (
	// CategoryTemperatures are temperature sensors and the control
	// temperature.
	CategoryTemperatures Category = "temperatures"

	// CategoryFans are fan speeds both measured and set.
	CategoryFans Category = "fans"

	// CategoryPower is the system power.
	CategoryPower Category = "power"

	// CategoryConnection is how the BMC answers.
	CategoryConnection Category = "connection"
)

// metrics maps every stored metric to what gpsu knows about it.
var metrics = map[store.Metric]metricInfo{
	store.MetricCPUTemperature:       {UnitCelsius, CategoryTemperatures, access.ChartReadings},
	store.MetricInletTemperature:     {UnitCelsius, CategoryTemperatures, access.ChartReadings},
	store.MetricExhaustTemperature:   {UnitCelsius, CategoryTemperatures, access.ChartReadings},
	store.MetricControlTemperature:   {UnitCelsius, CategoryTemperatures, access.ChartReadings},
	store.MetricCPUMax:               {UnitCelsius, CategoryTemperatures, access.ChartReadings},
	store.MetricCPUAverage:           {UnitCelsius, CategoryTemperatures, access.ChartReadings},
	store.MetricFanRPM:               {UnitRPM, CategoryFans, access.ChartReadings},
	store.MetricFanCommand:           {UnitPercent, CategoryFans, access.ChartReadings},
	store.MetricFanPolicy:            {UnitPercent, CategoryFans, access.ChartReadings},
	store.MetricFanTrial:             {UnitPercent, CategoryFans, access.ChartReadings},
	store.MetricAnticipation:         {UnitPercent, CategoryFans, access.ChartReadings},
	store.MetricAnticipationExpected: {UnitPercent, CategoryFans, access.ChartReadings},
	store.MetricPower:                {UnitWatts, CategoryPower, access.ChartReadings},
	store.MetricReadDuration:         {UnitSeconds, CategoryConnection, access.SeeConnection},
}

// Known reports a metric gpsu can chart.
//
// Parameters:
//   - metric: the metric.
//
// Returns:
//   - bool: true for a metric gpsu stores.
func Known(metric store.Metric) bool {
	_, ok := metrics[metric]

	return ok
}

// Allowed reports whether a role may chart a metric.
//
// Parameters:
//   - policy: the role's policy.
//   - metric: the metric.
//
// Returns:
//   - bool: true for a known metric the role has the capability to chart.
func Allowed(policy access.Policy, metric store.Metric) bool {
	info, ok := metrics[metric]

	return ok && policy.Can(info.capability)
}

// infoOf describes a stored series.
//
// Parameters:
//   - series: the series.
//
// Returns:
//   - SeriesInfo: its description.
//   - access.Capability: what a role needs to chart it.
//   - bool: false for a metric this gpsu does not know. No one charts it.
func infoOf(series *store.Series) (SeriesInfo, access.Capability, bool) {
	metric, ok := metrics[series.Metric]
	if !ok {
		return SeriesInfo{}, "", false
	}

	return SeriesInfo{
		Server: series.Server, Metric: series.Metric, Key: series.Key, Label: series.Label, Unit: metric.unit,
		Category: metric.category, ID: series.ID,
	}, metric.capability, true
}
