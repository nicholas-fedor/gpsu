// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package metrics

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
)

// errRead is a sensor read failure.
var errRead = errors.New("read failed")

// manualSample is a tick that read every sensor and set a manual speed.
//
// Returns:
//   - control.Sample: the sample.
func manualSample() control.Sample {
	return control.Sample{
		Time:    time.Unix(1000, 0),
		ReadErr: nil,
		SendErr: nil,
		Power:   &dcmi.PowerReading{Current: 112, Minimum: 0, Maximum: 0, Average: 0, Period: 0, Active: true},
		Command: control.Command{Reason: "", Mode: control.ModeManual, Percent: 12, Send: true},
		Fans:    []control.Fan{{Name: "Fan1", RPM: 3600}},
		Temperatures: []control.Temperature{
			{Name: "Temp", Role: control.RoleCPU, Celsius: 40, Number: 14},
			{Name: "Temp", Role: control.RoleCPU, Celsius: 42, Number: 15},
		},
		Decision: control.Decision{Reason: "", ControlTemp: 56, Percent: 11, Handoff: false},
		Readings: control.Readings{},
		Mode:     control.ModeManual,
		Percent:  12,
		Sent:     true,
		Passive:  false,
	}
}

// TestRecordManual covers a normal tick. It checks every reading and the
// mode. The policy's raw speed appears beside the governed one.
func TestRecordManual(t *testing.T) {
	t.Parallel()

	registry := prometheus.NewRegistry()
	New(registry).Record("r730xd", new(manualSample()))

	require.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(`
# HELP gpsu_temperature_celsius Temperature a selected sensor reads.
# TYPE gpsu_temperature_celsius gauge
gpsu_temperature_celsius{number="14",role="cpu",sensor="Temp",server="r730xd"} 40
gpsu_temperature_celsius{number="15",role="cpu",sensor="Temp",server="r730xd"} 42
# HELP gpsu_fan_rpm Fan speed a fan sensor reads.
# TYPE gpsu_fan_rpm gauge
gpsu_fan_rpm{fan="Fan1",server="r730xd"} 3600
# HELP gpsu_power_watts System power the DCMI power reading reports.
# TYPE gpsu_power_watts gauge
gpsu_power_watts{server="r730xd"} 112
# HELP gpsu_policy_percent Fan speed the policy asks for, with anticipation's ramp, before the hard limits.
# TYPE gpsu_policy_percent gauge
gpsu_policy_percent{server="r730xd"} 11
# HELP gpsu_fan_target_percent Last fan speed gpsu set while it controls the fans. A failed command leaves it unchanged.
# TYPE gpsu_fan_target_percent gauge
gpsu_fan_target_percent{server="r730xd"} 12
# HELP gpsu_mode 1 for who controls the fans: gpsu (manual), the iDRAC (auto), or unknown.
# TYPE gpsu_mode gauge
gpsu_mode{mode="auto",server="r730xd"} 0
gpsu_mode{mode="manual",server="r730xd"} 1
gpsu_mode{mode="unknown",server="r730xd"} 0
# HELP gpsu_last_control_success_timestamp_seconds When a control tick last read the sensors and sent any due command, or 0 before the first.
# TYPE gpsu_last_control_success_timestamp_seconds gauge
gpsu_last_control_success_timestamp_seconds{server="r730xd"} 1000
`), "gpsu_temperature_celsius", "gpsu_fan_rpm", "gpsu_power_watts", "gpsu_policy_percent",
		"gpsu_fan_target_percent", "gpsu_mode", "gpsu_last_control_success_timestamp_seconds"))
}

// TestRecordHandoff covers a failed read handing control to the iDRAC. The
// handoff is counted once while auto holds. Readings stay from the last good
// tick. The target speed is gone. A read without CPUs drops the control
// temperature and the policy speed.
func TestRecordHandoff(t *testing.T) {
	t.Parallel()

	registry := prometheus.NewRegistry()
	recorder := New(registry)
	recorder.Record("r730xd", new(manualSample()))

	failed := control.Sample{
		Time: time.Unix(1010, 0), ReadErr: errRead, SendErr: nil, Power: nil, Fans: nil, Temperatures: nil,
		Command:  control.Command{Reason: control.ReasonReadFailed, Mode: control.ModeAuto, Percent: 0, Send: true},
		Decision: control.Decision{}, Readings: control.Readings{}, Mode: control.ModeAuto, Sent: true,
		Passive: false,
	}
	recorder.Record("r730xd", &failed)
	recorder.Record("r730xd", &failed)

	assert.InDelta(t, 2, testutil.ToFloat64(recorder.readErrors.WithLabelValues("r730xd")), 0)
	assert.InDelta(t, 1, testutil.ToFloat64(recorder.handoffs.WithLabelValues("r730xd", "read_failed")), 0)
	assert.InDelta(t, 1000, testutil.ToFloat64(recorder.lastSuccess.WithLabelValues("r730xd")), 0)
	assert.InDelta(t, 1010, testutil.ToFloat64(recorder.lastTick.WithLabelValues("r730xd")), 0)
	assert.Equal(t, 2, testutil.CollectAndCount(recorder.temperature))
	assert.Equal(t, 0, testutil.CollectAndCount(recorder.targetPercent))

	blind := manualSample()
	blind.Readings.CPUs = nil
	blind.Decision = control.Decision{Reason: control.ReasonNoCPU, ControlTemp: 0, Percent: 0, Handoff: true}
	recorder.Record("r730xd", &blind)

	assert.Equal(t, 0, testutil.CollectAndCount(recorder.controlTemp), "no CPU reading has no control temperature")
	assert.Equal(t, 0, testutil.CollectAndCount(recorder.policyPercent), "a handoff has no policy speed")
}

// TestRecorderJoin covers a server that joined. Its last success is 0 before its
// first tick and after a failed one.
func TestRecorderJoin(t *testing.T) {
	t.Parallel()

	recorder := New(prometheus.NewRegistry())
	recorder.Join("r730xd")

	require.Equal(t, 1, testutil.CollectAndCount(recorder.lastSuccess))
	assert.Zero(t, testutil.ToFloat64(recorder.lastSuccess.WithLabelValues("r730xd")))

	sample := manualSample()
	sample.ReadErr = errRead
	recorder.Record("r730xd", &sample)

	assert.Zero(t, testutil.ToFloat64(recorder.lastSuccess.WithLabelValues("r730xd")))
}

// TestRecordFailedCommand covers a fan command that fails. The target stays at
// the speed the iDRAC last confirmed.
func TestRecordFailedCommand(t *testing.T) {
	t.Parallel()

	recorder := New(prometheus.NewRegistry())

	sample := manualSample()
	sample.Command.Percent, sample.SendErr = 100, errRead
	recorder.Record("r730xd", &sample)

	assert.InDelta(t, 12, testutil.ToFloat64(recorder.targetPercent.WithLabelValues("r730xd")), 0)
}

// TestRecordDropsMissing covers a sensor, fan, or power reading that stops
// reading and loses its series. It also covers a failed send being counted.
func TestRecordDropsMissing(t *testing.T) {
	t.Parallel()

	registry := prometheus.NewRegistry()
	recorder := New(registry)
	recorder.Record("r730xd", new(manualSample()))

	sample := manualSample()
	sample.Temperatures, sample.Fans, sample.Power = sample.Temperatures[:1], nil, nil
	sample.SendErr, sample.Sent, sample.Passive = errRead, false, true
	recorder.Record("r730xd", &sample)

	assert.Equal(t, 1, testutil.CollectAndCount(recorder.temperature))
	assert.Equal(t, 0, testutil.CollectAndCount(recorder.fanRPM))
	assert.Equal(t, 0, testutil.CollectAndCount(recorder.powerWatts))
	assert.InDelta(t, 1, testutil.ToFloat64(recorder.sendErrors.WithLabelValues("r730xd")), 0)
	assert.InDelta(t, 1, testutil.ToFloat64(recorder.passive.WithLabelValues("r730xd")), 0)
}

// TestRecordRamps covers the points anticipation added and expected. Expected
// load that anticipation leaves alone still shows. A server without anticipation
// has neither series. A failed read ends both.
func TestRecordRamps(t *testing.T) {
	t.Parallel()

	registry := prometheus.NewRegistry()
	recorder := New(registry)
	recorder.Record("r720", new(manualSample()))

	skipped := manualSample()
	skipped.Ramp, skipped.Expected = new(0.0), new(8.0)
	recorder.Record("r730xd", &skipped)

	require.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(`
# HELP gpsu_anticipation_expected_percent Points of fan speed anticipation would add for expected load, whether it added them or not.
# TYPE gpsu_anticipation_expected_percent gauge
gpsu_anticipation_expected_percent{server="r730xd"} 8
# HELP gpsu_anticipation_percent Points of fan speed anticipation added to the policy's speed, before any override.
# TYPE gpsu_anticipation_percent gauge
gpsu_anticipation_percent{server="r730xd"} 0
`), "gpsu_anticipation_percent", "gpsu_anticipation_expected_percent"))

	failed := manualSample()
	failed.ReadErr = errRead
	recorder.Record("r730xd", &failed)

	assert.Equal(t, 0, testutil.CollectAndCount(recorder.ramp))
	assert.Equal(t, 0, testutil.CollectAndCount(recorder.expectedRamp))
}

// TestHandler covers serving the registry in the text format.
func TestHandler(t *testing.T) {
	t.Parallel()

	registry := prometheus.NewRegistry()
	New(registry).Record("r730xd", new(manualSample()))

	server := httptest.NewServer(Handler(registry))
	t.Cleanup(server.Close)

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, http.NoBody)
	require.NoError(t, err)

	response, err := server.Client().Do(request)
	require.NoError(t, err)

	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, response.StatusCode)
	assert.Contains(t, string(body), `gpsu_fan_rpm{fan="Fan1",server="r730xd"} 3600`)
}

// TestRecorderForget covers a server that left. Its series go. Another
// server's stay.
func TestRecorderForget(t *testing.T) {
	t.Parallel()

	registry := prometheus.NewRegistry()
	recorder := New(registry)

	left := manualSample()
	left.Ramp, left.Expected = new(8.0), new(8.0)
	recorder.Record("r730xd", &left)
	recorder.Record("r720", new(manualSample()))

	recorder.Forget("r730xd")

	families, err := registry.Gather()
	require.NoError(t, err)

	for _, family := range families {
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				assert.False(t, label.GetName() == "server" && label.GetValue() == "r730xd",
					"%s still has a series for r730xd", family.GetName())
			}
		}
	}

	assert.NotEmpty(t, families)
}
