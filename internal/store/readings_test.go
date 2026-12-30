// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// sensorSample is a manual tick at timeMS. It read two processor sensors
// sharing a name, the inlet, and two fans. The hottest processor is at cpu.
//
// Parameters:
//   - timeMS: the tick's time in Unix milliseconds.
//   - cpu: the hottest processor's temperature.
//
// Returns:
//   - *control.Sample: the sample.
func sensorSample(timeMS int64, cpu float64) *control.Sample {
	sample := manualSample(timeMS)
	sample.ReadDuration = 250 * time.Millisecond
	sample.Readings.CPUs = []float64{cpu - 2, cpu}
	sample.Temperatures = []control.Temperature{
		{Name: "Temp", Role: control.RoleCPU, Celsius: cpu - 2, Number: 0x0e},
		{Name: "Temp", Role: control.RoleCPU, Celsius: cpu, Number: 0x0f},
		{Name: "Inlet Temp", Role: control.RoleInlet, Celsius: 22, Number: 0x04},
	}
	sample.Fans = []control.Fan{{Name: "Fan1", RPM: 3600, Number: 0x30}, {Name: "Fan2", RPM: 3480, Number: 0x31}}

	return sample
}

// seriesNamed returns the ID of a listed series.
//
// Parameters:
//   - t: the test.
//   - list: the series.
//   - metric: the series' metric.
//   - key: the series' key.
//
// Returns:
//   - int64: the ID.
func seriesNamed(t *testing.T, list []Series, metric Metric, key string) int64 {
	t.Helper()

	for _, series := range list {
		if series.Metric == metric && series.Key == key {
			return series.ID
		}
	}

	require.Failf(t, "series not found", "%s %q", metric, key)

	return 0
}

// TestReadingsOf covers what a tick stores. A tick stores every sensor and
// fan by number, the controller's values, and the read time. After a failed
// read, it stores only what still read. A tick without a CPU reading stores
// no control temperature. A hand-off stores no policy speed. A failed command
// stores the last speed the iDRAC confirmed. A running trial stores its speed
// and its ramp.
func TestReadingsOf(t *testing.T) {
	t.Parallel()

	values := map[seriesRef]float64{}
	labels := map[seriesRef]string{}

	for _, value := range readingsOf("r730xd", sensorSample(minute, 44)) {
		values[value.ref] = value.value
		labels[value.ref] = value.label
	}

	ref := func(metric Metric, key string) seriesRef {
		return seriesRef{server: "r730xd", metric: metric, key: key}
	}

	assert.Equal(t, map[seriesRef]float64{
		ref(MetricCPUTemperature, "0x0e"):   42,
		ref(MetricCPUTemperature, "0x0f"):   44,
		ref(MetricInletTemperature, "0x04"): 22,
		ref(MetricFanRPM, "0x30"):           3600,
		ref(MetricFanRPM, "0x31"):           3480,
		ref(MetricCPUMax, ""):               44,
		ref(MetricCPUAverage, ""):           43,
		ref(MetricControlTemperature, ""):   56,
		ref(MetricFanPolicy, ""):            11,
		ref(MetricPower, ""):                112,
		ref(MetricFanCommand, ""):           12,
		ref(MetricReadDuration, ""):         0.25,
	}, values)
	assert.Equal(t, "Temp", labels[ref(MetricCPUTemperature, "0x0f")])
	assert.Empty(t, labels[ref(MetricCPUMax, "")])

	failed := readingsOf("r730xd", failedSample(minute))
	require.Len(t, failed, 1)
	assert.Equal(t, MetricReadDuration, failed[0].ref.metric)

	handoff := manualSample(minute)
	handoff.Decision.Handoff = true

	for _, value := range readingsOf("r730xd", handoff) {
		assert.NotEqual(t, MetricFanPolicy, value.ref.metric, "a hand-off has no policy speed")
	}

	blind := manualSample(minute)
	blind.Readings.CPUs, blind.Decision = nil, control.Decision{
		Reason: control.ReasonNoCPU, ControlTemp: 0, Percent: 0, Handoff: true,
	}

	for _, value := range readingsOf("r730xd", blind) {
		assert.NotEqual(t, MetricControlTemperature, value.ref.metric, "no CPU reading has no control temperature")
	}

	row := rowOf("r730xd", blind)
	assert.Nil(t, row.controlTemp, "the tick stores no control temperature")
	assert.Nil(t, row.policyPercent, "the tick stores no policy speed")

	refused := manualSample(minute)
	refused.Command.Percent, refused.SendErr = 100, errRead

	assert.Equal(t, int64(12), *rowOf("r730xd", refused).commandPercent, "a failed command changes no speed")

	assert.Contains(t, readingsOf("r730xd", refused), reading{
		ref: seriesRef{server: "r730xd", metric: MetricFanCommand, key: ""}, label: "", value: 12,
	}, "a failed command changes no speed")

	trial := sensorSample(minute, 44)
	trial.Trial, trial.Ramp, trial.Expected = new(27.0), new(0.0), new(16.0)

	recorded := map[Metric]float64{}
	for _, value := range readingsOf("r730xd", trial) {
		recorded[value.ref.metric] = value.value
	}

	assert.InDelta(t, 27, recorded[MetricFanTrial], 0, "a running trial stores its speed")
	assert.Zero(t, recorded[MetricAnticipation], "and anticipation the ramp it applied")
	assert.InDelta(t, 16, recorded[MetricAnticipationExpected], 0, "and the ramp it expected")
}

// TestReadingBuckets covers the stored series and both bucket queries. Raw
// readings are grouped by step. Five-minute summaries are merged by weight.
// Readings newer than the newest summary are added to them. A series without
// summaries reads only its readings.
func TestReadingBuckets(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			insert(t, store,
				rowOf("r730xd", sensorSample(1*minute, 40)),
				rowOf("r730xd", sensorSample(2*minute, 50)),
				rowOf("r730xd", sensorSample(6*minute, 60)),
				rowOf("r720", sensorSample(1*minute, 70)))

			list, err := store.ListSeries(t.Context(), "r730xd")
			require.NoError(t, err)
			require.Len(t, list, 12)

			cpu := seriesNamed(t, list, MetricCPUMax, "")
			window := Window{From: time.UnixMilli(0), To: time.UnixMilli(10 * minute), Step: 5 * time.Minute}

			raw, err := store.ReadingBuckets(t.Context(), cpu, window)
			require.NoError(t, err)
			assert.Equal(t, []Bucket{
				{Time: time.UnixMilli(0), Min: 40, Avg: 45, Max: 50, Count: 2},
				{Time: time.UnixMilli(5 * minute), Min: 60, Avg: 60, Max: 60, Count: 1},
			}, raw)

			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(15*minute),
				Retention{Raw: 24 * time.Hour, Rollup: 48 * time.Hour}, idle))
			insert(t, store, rowOf("r730xd", sensorSample(11*minute, 80)))

			window.Step = 10 * time.Minute
			window.To = time.UnixMilli(20 * minute)

			newest := Bucket{Time: time.UnixMilli(10 * minute), Min: 80, Avg: 80, Max: 80, Count: 1}

			rolled, err := store.RollupBuckets(t.Context(), cpu, window)
			require.NoError(t, err)
			require.Len(t, rolled, 2, "the newest reading is not summarized yet")
			assert.Equal(t, 3, rolled[0].Count)
			assert.InDelta(t, 50, rolled[0].Avg, 1e-9)
			assert.InDelta(t, 40, rolled[0].Min, 1e-9)
			assert.InDelta(t, 60, rolled[0].Max, 1e-9)
			assert.Equal(t, newest, rolled[1])

			insert(t, store, rowOf("r730xd", sensorSample(12*minute, 90)), rowOf("r620", sensorSample(1*minute, 30)))

			window.From = time.UnixMilli(12 * minute)
			rolled, err = store.RollupBuckets(t.Context(), cpu, window)
			require.NoError(t, err)
			assert.Equal(t, []Bucket{{Time: newest.Time, Min: 90, Avg: 90, Max: 90, Count: 1}}, rolled,
				"a window after the newest summary starts at its own start")

			list, err = store.ListSeries(t.Context(), "r620")
			require.NoError(t, err)

			window.From = time.UnixMilli(0)
			rolled, err = store.RollupBuckets(t.Context(), seriesNamed(t, list, MetricCPUMax, ""), window)
			require.NoError(t, err)
			assert.Equal(t, []Bucket{{Time: time.UnixMilli(0), Min: 30, Avg: 30, Max: 30, Count: 1}}, rolled,
				"a series without summaries reads its readings")

			series, err := store.GetSeries(t.Context(), cpu)
			require.NoError(t, err)
			assert.Equal(t, MetricCPUMax, series.Metric)

			_, err = store.GetSeries(t.Context(), -1)
			require.ErrorIs(t, err, ErrNotFound)
		})
	}
}

// TestSeriesRelabel covers a renamed sensor: its series keeps its ID and
// readings and takes the new name.
func TestSeriesRelabel(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			insert(t, store, rowOf("r730xd", sensorSample(1*minute, 40)))

			renamed := sensorSample(2*minute, 41)
			renamed.Fans[0].Name = "Fan1A"

			insert(t, store, rowOf("r730xd", renamed))

			list, err := store.ListSeries(t.Context(), "r730xd")
			require.NoError(t, err)
			require.Len(t, list, 12)

			fan := seriesNamed(t, list, MetricFanRPM, "0x30")

			for _, series := range list {
				if series.ID == fan {
					assert.Equal(t, "Fan1A", series.Label)
				}
			}

			buckets, err := store.ReadingBuckets(t.Context(), fan,
				Window{From: time.UnixMilli(0), To: time.UnixMilli(5 * minute), Step: time.Minute})
			require.NoError(t, err)
			assert.Len(t, buckets, 2)
		})
	}
}

// TestMaintainExpiresReadings covers retention: readings and their summaries
// go once they are older than what is kept.
func TestMaintainExpiresReadings(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)

			insert(t, store, rowOf("r730xd", sensorSample(1*minute, 40)))

			retention := Retention{Raw: 10 * time.Minute, Rollup: 20 * time.Minute}

			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(15*minute), retention, idle))
			assert.Zero(t, count(t, store, "readings"))
			assert.Equal(t, 12, count(t, store, "reading_rollups"))

			require.NoError(t, store.Maintain(t.Context(), time.UnixMilli(30*minute), retention, idle))
			assert.Zero(t, count(t, store, "reading_rollups"))
		})
	}
}
