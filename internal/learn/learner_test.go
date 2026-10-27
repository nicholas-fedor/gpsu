// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package learn

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// fakeHistory serves ticks from a simulated server. At 25 percent its
// hottest CPU holds at 67 degrees. Slower speeds run it hotter.
type fakeHistory struct {
	// err fails every read when set.
	err error
}

// fakeCurves keeps each server's state and what learning stores.
type fakeCurves struct {
	// views are each server's curve and state.
	views map[string]revisions.View

	// learned are the curves learning stored by server.
	learned map[string]curve.Curve

	// err fails every call when set.
	err error

	// mu guards learned.
	mu sync.Mutex
}

// logger records what learning says.
type logger struct {
	// messages are the messages in order.
	messages []string

	// mu guards messages.
	mu sync.Mutex
}

// ControlTicks returns three days of four fan speeds. Each speed holds for 30
// minutes.
//
// Parameters:
//   - span: the server and the times.
//
// Returns:
//   - []store.Tick: the ticks.
//   - error: the history's error.
func (f *fakeHistory) ControlTicks(_ context.Context, span store.Span) ([]store.Tick, error) {
	if f.err != nil {
		return nil, f.err
	}

	if span.Server == "quiet" {
		return nil, nil
	}

	ticks := make([]store.Tick, 0, 3*4*180)

	for day := range 3 {
		for i, fan := range []float64{20, 30, 40, 50} {
			from := span.From.Add(time.Duration(day)*24*time.Hour + time.Duration(i)*time.Hour)
			cpu := 22 + 200*(0.3-0.003*fan)

			for tick := range 180 {
				ticks = append(ticks, store.Tick{
					Time: from.Add(time.Duration(tick) * 10 * time.Second), CPUMax: cpu, Inlet: 22, PowerWatts: 200,
					ControlTemp: cpu + 15, CommandPercent: fan,
				})
			}
		}
	}

	return ticks, nil
}

// Get returns a server's curve and state.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - revisions.View: the curve and state.
//   - error: the curves' error.
func (f *fakeCurves) Get(_ context.Context, server string) (revisions.View, error) {
	if f.err != nil {
		return revisions.View{}, f.err
	}

	return f.views[server], nil
}

// Learned keeps a proposed curve.
//
// Parameters:
//   - server: the server's name.
//   - proposed: the curve.
//
// Returns:
//   - store.Revision: the revision.
//   - bool: true.
//   - error: nil.
func (f *fakeCurves) Learned(
	_ context.Context, server string, proposed curve.Curve, reason string,
) (store.Revision, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.learned[server] = proposed

	return store.Revision{Server: server, Author: store.ActorDaemon, Reason: reason, Curve: proposed}, true, nil
}

// Debug discards a message.
func (*logger) Debug(context.Context, string, ...any) {}

// Info records a message.
//
// Parameters:
//   - msg: the message.
func (l *logger) Info(_ context.Context, msg string, _ ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.messages = append(l.messages, msg)
}

// Warn records a message.
//
// Parameters:
//   - msg: the message.
func (l *logger) Warn(ctx context.Context, msg string, args ...any) {
	l.Info(ctx, msg, args...)
}

// learning is a server state with learning on.
var learning = store.CurveState{Learning: true}

// serverMap is each server learning knows by name.
type serverMap map[string]Server

// Names returns every server's name in order.
//
// Returns:
//   - []string: the names.
func (m serverMap) Names() []string {
	return slices.Sorted(maps.Keys(m))
}

// Server returns a server.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - Server: the server.
//   - bool: false for an unknown server.
func (m serverMap) Server(name string) (Server, bool) {
	found, ok := m[name]

	return found, ok
}

// newLearner returns a learner of four servers. r730xd learns. pinned learns
// but is pinned. off does not learn. quiet learns but has no readings.
//
// Parameters:
//   - history: the history.
//   - running: the curves.
//   - log: the logger.
//
// Returns:
//   - *Learner: the learner.
func newLearner(history *fakeHistory, running *fakeCurves, log *logger) *Learner {
	limits := control.Limits{MinPercent: 10, MaxPercent: 100, MaxFallPerMinute: 30, ReturnMargin: 3}
	servers := serverMap{}

	for _, name := range []string{"r730xd", "pinned", "off", "quiet"} {
		servers[name] = Server{Limits: limits, Interval: 10 * time.Second}
	}

	return New(Config{
		Ticks: history, Curves: running, Log: log, Now: time.Now, Servers: servers, Target: 70, Margin: 3, Step: 2,
		Window: 7 * 24 * time.Hour, MinWindows: 3,
	})
}

// curvesOf returns the four servers' curves. Each has a point at 30 percent
// near the readings.
//
// Returns:
//   - *fakeCurves: the curves.
func curvesOf() *fakeCurves {
	active := curve.Curve{{Temp: 79, Percent: 30}, {Temp: 90, Percent: 60}}
	pinned := learning
	pinned.Pinned = true

	return &fakeCurves{
		views: map[string]revisions.View{
			"r730xd": {State: learning, Active: active}, "pinned": {State: pinned, Active: active},
			"off": {Active: active}, "quiet": {State: learning, Active: active},
		},
		learned: map[string]curve.Curve{}, err: nil, mu: sync.Mutex{},
	}
}

// TestLearn covers a learning run. The server that learns gets a curve one
// step slower. A pinned server and one that does not learn get nothing. A
// server without readings says so.
func TestLearn(t *testing.T) {
	t.Parallel()

	running, log := curvesOf(), &logger{}
	newLearner(&fakeHistory{}, running, log).Learn(t.Context())

	require.Len(t, running.learned, 1)
	assert.InDelta(t, 28, running.learned["r730xd"][0].Percent, 0)
	assert.Contains(t, log.messages, "Learned a new curve")
	assert.Contains(t, log.messages, "Nothing to learn from: no readings with power while gpsu set the fans")
}

// TestLearnFails covers curves and readings that cannot be read. Each
// server's failure is logged. Nothing is learned.
func TestLearnFails(t *testing.T) {
	t.Parallel()

	broken := curvesOf()
	broken.err = errors.New("database gone")

	log := &logger{}
	newLearner(&fakeHistory{}, broken, log).Learn(t.Context())
	assert.Len(t, log.messages, 4)

	log = &logger{}
	newLearner(&fakeHistory{err: errors.New("database gone")}, curvesOf(), log).Learn(t.Context())
	assert.Contains(t, log.messages, "Learning a server's curve failed")
}

// TestRun covers the daily schedule. Learning runs at the time of day.
func TestRun(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		running := curvesOf()
		learner := newLearner(&fakeHistory{}, running, &logger{})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})

		go func() {
			defer close(done)

			learner.Run(ctx, util.TimeOfDay{Hour: 4, Minute: 0}, time.UTC)
		}()

		time.Sleep(4*time.Hour + time.Second)
		synctest.Wait()

		running.mu.Lock()
		assert.Len(t, running.learned, 1)
		running.mu.Unlock()

		cancel()
		<-done
	})
}

// TestReasonOf covers the reason a revision gives. It counts the points
// that slow and speed up. It also says the hottest CPU predicted.
func TestReasonOf(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Learned from 12 steady windows. 2 points slower by up to 2%. 1 point faster by up to 1.5%. "+
		"The hottest CPU is predicted at 66.4 °C or less.", ReasonOf(&Proposal{Changes: []Change{
		{Temp: 50, From: 30, To: 29, Predicted: 64},
		{Temp: 60, From: 40, To: 38, Predicted: 66.43},
		{Temp: 70, From: 50, To: 51.5, Predicted: math.NaN()},
	}}, 12))

	assert.Equal(t, "Learned from 3 steady windows. 1 point faster by up to 2%.", ReasonOf(&Proposal{
		Changes: []Change{{Temp: 70, From: 50, To: 52, Predicted: math.NaN()}},
	}, 3))
}
