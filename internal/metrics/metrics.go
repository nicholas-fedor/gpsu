// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package metrics

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// Recorder turns control samples into Prometheus metrics.
type Recorder struct {
	// temperature is gpsu_temperature_celsius.
	temperature *prometheus.GaugeVec

	// fanRPM is gpsu_fan_rpm.
	fanRPM *prometheus.GaugeVec

	// powerWatts is gpsu_power_watts.
	powerWatts *prometheus.GaugeVec

	// controlTemp is gpsu_control_temperature_celsius.
	controlTemp *prometheus.GaugeVec

	// policyPercent is gpsu_policy_percent.
	policyPercent *prometheus.GaugeVec

	// ramp is gpsu_anticipation_percent.
	ramp *prometheus.GaugeVec

	// expectedRamp is gpsu_anticipation_expected_percent.
	expectedRamp *prometheus.GaugeVec

	// targetPercent is gpsu_fan_target_percent.
	targetPercent *prometheus.GaugeVec

	// mode is gpsu_mode.
	mode *prometheus.GaugeVec

	// passive is gpsu_passive.
	passive *prometheus.GaugeVec

	// readErrors is gpsu_read_errors_total.
	readErrors *prometheus.CounterVec

	// sendErrors is gpsu_send_errors_total.
	sendErrors *prometheus.CounterVec

	// handoffs is gpsu_handoffs_total.
	handoffs *prometheus.CounterVec

	// lastTick is gpsu_last_tick_timestamp_seconds.
	lastTick *prometheus.GaugeVec

	// lastSuccess is gpsu_last_control_success_timestamp_seconds.
	lastSuccess *prometheus.GaugeVec

	// modes are the modes last recorded by server.
	modes map[string]control.Mode

	// mu guards modes and serializes each sample's updates.
	mu sync.Mutex
}

// Label names.
const (
	labelServer = "server"
	labelRole   = "role"
	labelSensor = "sensor"
	labelNumber = "number"
	labelFan    = "fan"
	labelMode   = "mode"
	labelReason = "reason"
)

// namespace prefixes every metric name.
const namespace = "gpsu"

var _ control.Recorder = (*Recorder)(nil)

// modes are every mode. That way gpsu_mode has a series for each.
var modes = []control.Mode{control.ModeUnknown, control.ModeManual, control.ModeAuto}

// New returns a recorder whose metrics are registered with registerer.
//
// Parameters:
//   - registerer: where to register the metrics.
//
// Returns:
//   - *Recorder: the recorder.
func New(registerer prometheus.Registerer) *Recorder {
	factory := func(name, help string, labels ...string) *prometheus.GaugeVec {
		gauge := prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace, Subsystem: "", Name: name, Help: help, Unit: "", ConstLabels: nil,
		}, labels)
		registerer.MustRegister(gauge)

		return gauge
	}
	counter := func(name, help string, labels ...string) *prometheus.CounterVec {
		vec := prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Subsystem: "", Name: name, Help: help, Unit: "", ConstLabels: nil,
		}, labels)
		registerer.MustRegister(vec)

		return vec
	}

	return &Recorder{
		temperature: factory("temperature_celsius", "Temperature a selected sensor reads.",
			labelServer, labelRole, labelSensor, labelNumber),
		fanRPM:     factory("fan_rpm", "Fan speed a fan sensor reads.", labelServer, labelFan),
		powerWatts: factory("power_watts", "System power the DCMI power reading reports.", labelServer),
		controlTemp: factory("control_temperature_celsius",
			"Temperature the policy's curve is read at, after aggregation and the inlet offset.", labelServer),
		policyPercent: factory("policy_percent",
			"Fan speed the policy asks for, with anticipation's ramp, before the hard limits.", labelServer),
		ramp: factory("anticipation_percent",
			"Points of fan speed anticipation added to the policy's speed, before any override.", labelServer),
		expectedRamp: factory("anticipation_expected_percent",
			"Points of fan speed anticipation would add for expected load, whether it added them or not.", labelServer),
		targetPercent: factory("fan_target_percent",
			"Last fan speed gpsu set while it controls the fans. A failed command leaves it unchanged.", labelServer),
		mode: factory("mode", "1 for who controls the fans: gpsu (manual), the iDRAC (auto), or unknown.",
			labelServer, labelMode),
		passive: factory("passive", "1 when the server is in passive mode and no fan command is sent.",
			labelServer),
		readErrors: counter("read_errors_total", "Control ticks whose sensors could not be read.", labelServer),
		sendErrors: counter("send_errors_total", "Fan commands the BMC did not accept.", labelServer),
		handoffs: counter("handoffs_total", "Times fan control went to the iDRAC, by reason.",
			labelServer, labelReason),
		lastTick: factory("last_tick_timestamp_seconds", "When the last control tick ran.", labelServer),
		lastSuccess: factory("last_control_success_timestamp_seconds",
			"When a control tick last read the sensors and sent any due command, or 0 before the first.", labelServer),
		modes: make(map[string]control.Mode),
		mu:    sync.Mutex{},
	}
}

// Handler returns the handler that serves a gatherer's metrics.
//
// Parameters:
//   - gatherer: the metrics to serve.
//
// Returns:
//   - [http.Handler]: the handler.
func Handler(gatherer prometheus.Gatherer) http.Handler {
	return promhttp.HandlerFor(gatherer, promhttp.HandlerOpts{})
}

// Forget deletes every series of a server. A server that left then leaves no
// stale gauge behind.
//
// Parameters:
//   - server: the server's name.
func (r *Recorder) Forget(server string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	labels := prometheus.Labels{labelServer: server}

	for _, gauge := range []*prometheus.GaugeVec{
		r.temperature, r.fanRPM, r.powerWatts, r.controlTemp, r.policyPercent, r.ramp, r.expectedRamp,
		r.targetPercent, r.mode, r.passive, r.lastTick, r.lastSuccess,
	} {
		gauge.DeletePartialMatch(labels)
	}

	for _, counter := range []*prometheus.CounterVec{r.readErrors, r.sendErrors, r.handoffs} {
		counter.DeletePartialMatch(labels)
	}

	delete(r.modes, server)
}

// Join starts a server's last success at 0. An alert on its age then also covers
// a server whose first tick hasn't ended. Call it before the server's first tick.
//
// Parameters:
//   - server: the server's name.
func (r *Recorder) Join(server string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.lastSuccess.WithLabelValues(server).Set(0)
}

// Record updates the metrics from one sample. Sensors and fans that did not
// read in this sample lose their series.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
func (r *Recorder) Record(server string, sample *control.Sample) {
	r.mu.Lock()
	defer r.mu.Unlock()

	labels := prometheus.Labels{labelServer: server}
	timestamp := float64(sample.Time.UnixNano()) / float64(time.Second)

	r.lastTick.With(labels).Set(timestamp)
	r.passive.With(labels).Set(boolValue(sample.Passive))

	if sample.ReadErr != nil {
		r.readErrors.With(labels).Inc()
	} else {
		r.recordReadings(server, sample)
	}

	if sample.SendErr != nil {
		r.sendErrors.With(labels).Inc()
	} else if sample.ReadErr == nil {
		r.lastSuccess.With(labels).Set(timestamp)
	}

	recordRamp(r.ramp, server, sample.Ramp)
	recordRamp(r.expectedRamp, server, sample.Expected)
	r.recordMode(server, sample)
}

// recordMode updates the mode, target speed, and handoff count.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
func (r *Recorder) recordMode(server string, sample *control.Sample) {
	labels := prometheus.Labels{labelServer: server}

	for _, mode := range modes {
		r.mode.WithLabelValues(server, string(mode)).Set(boolValue(mode == sample.Mode))
	}

	if percent, manual := sample.ManualPercent(); manual {
		r.targetPercent.With(labels).Set(float64(percent))
	} else {
		r.targetPercent.Delete(labels)
	}

	previous := r.modes[server]
	if sample.Mode == control.ModeAuto && previous != control.ModeAuto {
		r.handoffs.WithLabelValues(server, string(sample.Command.Reason)).Inc()
	}

	r.modes[server] = sample.Mode
}

// recordReadings replaces the server's readings with a sample's.
//
// Parameters:
//   - server: the server's name.
//   - sample: a sample whose sensors read.
func (r *Recorder) recordReadings(server string, sample *control.Sample) {
	labels := prometheus.Labels{labelServer: server}

	r.temperature.DeletePartialMatch(labels)

	for _, temperature := range sample.Temperatures {
		r.temperature.WithLabelValues(server, string(temperature.Role), temperature.Name,
			strconv.Itoa(int(temperature.Number))).Set(temperature.Celsius)
	}

	r.fanRPM.DeletePartialMatch(labels)

	for _, fan := range sample.Fans {
		r.fanRPM.WithLabelValues(server, fan.Name).Set(fan.RPM)
	}

	if sample.Power != nil {
		r.powerWatts.With(labels).Set(float64(sample.Power.Current))
	} else {
		r.powerWatts.Delete(labels)
	}

	if len(sample.Readings.CPUs) > 0 {
		r.controlTemp.With(labels).Set(sample.Decision.ControlTemp)
	} else {
		r.controlTemp.Delete(labels)
	}

	if sample.Decision.Handoff {
		r.policyPercent.Delete(labels)
	} else {
		r.policyPercent.With(labels).Set(sample.Decision.Percent)
	}
}

// recordRamp sets a server's ramp, or deletes its series when it has none.
//
// Parameters:
//   - gauge: the ramp's gauge.
//   - server: the server's name.
//   - points: the ramp in points of fan speed, or nil.
func recordRamp(gauge *prometheus.GaugeVec, server string, points *float64) {
	if points == nil {
		gauge.DeleteLabelValues(server)

		return
	}

	gauge.WithLabelValues(server).Set(*points)
}

// boolValue returns 1 for true and 0 for false.
//
// Parameters:
//   - value: the value.
//
// Returns:
//   - float64: 1 or 0.
func boolValue(value bool) float64 { //nolint:revive // Converts a value and selects no behavior.
	if value {
		return 1
	}

	return 0
}
