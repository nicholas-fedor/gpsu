// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package metrics

import (
	"context"
	"fmt"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
)

// Session times every request a session sends and counts its failures.
type Session struct {
	control.Session

	// instruments are the metrics the requests update.
	instruments *Instruments

	// server is the server's name.
	server string
}

// Instruments of the IPMI requests.
type Instruments struct {
	// duration is gpsu_ipmi_request_duration_seconds.
	duration *prometheus.HistogramVec

	// errors is gpsu_ipmi_errors_total.
	errors *prometheus.CounterVec
}

// IPMI error kinds. They are metric label values. The set must stay fixed.
const (
	// kindTransport is a request that got no response.
	kindTransport = "transport"

	// kindCompletion is a response whose completion code is not success.
	kindCompletion = "completion"
)

// labelCommand names an IPMI command by network function and command number.
const labelCommand = "command"

// labelKind names an IPMI error kind.
const labelKind = "kind"

var _ control.Session = (*Session)(nil)

// requestBuckets are the request duration buckets. They run from a fast reply
// on the local network to a request that waited out its retries.
var requestBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// NewInstruments returns the IPMI request metrics. It registers them with
// registerer.
//
// Parameters:
//   - registerer: where to register the metrics.
//
// Returns:
//   - *Instruments: the metrics.
func NewInstruments(registerer prometheus.Registerer) *Instruments {
	//nolint:exhaustruct_v5 // Native histograms stay off.
	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace, Name: "ipmi_request_duration_seconds",
		Help:    "Time an IPMI request took, including retries and opening a session.",
		Buckets: requestBuckets,
	}, []string{labelServer, labelCommand})
	errorCount := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "", Name: "ipmi_errors_total", Unit: "",
		Help:        "IPMI requests that got no response, or a completion code other than success.",
		ConstLabels: nil,
	}, []string{labelServer, labelCommand, labelKind})

	registerer.MustRegister(duration, errorCount)

	return &Instruments{duration: duration, errors: errorCount}
}

// Forget deletes every IPMI series of a server.
//
// Parameters:
//   - server: the server's name.
func (i *Instruments) Forget(server string) {
	labels := prometheus.Labels{labelServer: server}
	i.duration.DeletePartialMatch(labels)
	i.errors.DeletePartialMatch(labels)
}

// Instrument wraps a server's session so its requests are measured.
//
// Parameters:
//   - server: the server's name.
//   - session: the session.
//
// Returns:
//   - *Session: the measured session.
func (i *Instruments) Instrument(server string, session control.Session) *Session {
	return &Session{Session: session, instruments: i, server: server}
}

// Send sends a request through the wrapped session and measures it.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the wrapped session's response.
//   - error: the wrapped session's error.
func (s *Session) Send(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	start := time.Now()
	resp, err := s.Session.Send(ctx, req)
	command := fmt.Sprintf("0x%02X/0x%02X", uint8(req.NetFn), req.Command)

	s.instruments.duration.WithLabelValues(s.server, command).Observe(time.Since(start).Seconds())

	switch {
	case err != nil:
		s.instruments.errors.WithLabelValues(s.server, command, kindTransport).Inc()
	case resp.Code != ipmi.CompletionOK:
		s.instruments.errors.WithLabelValues(s.server, command, kindCompletion).Inc()
	default:
	}

	return resp, err //nolint:wrapcheck // The decorator passes the session's result through unchanged.
}
