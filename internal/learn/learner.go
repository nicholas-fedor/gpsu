// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package learn

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Ticks reads the ticks learning learns from.
type Ticks interface {
	// ControlTicks returns a server's ticks in which gpsu set the fans.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - span: the server and the times.
	//
	// Returns:
	//   - []store.Tick: the ticks in oldest-first order.
	//   - error: a failed query.
	ControlTicks(ctx context.Context, span store.Span) ([]store.Tick, error)
}

// Curves reads each server's curve and keeps what learning proposes.
type Curves interface {
	// Get returns a server's curve and its state.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server's name.
	//
	// Returns:
	//   - revisions.View: the curve and its state.
	//   - error: a failed query.
	Get(ctx context.Context, server string) (revisions.View, error)

	// Learned stores and runs a proposed curve. It does neither when learning
	// is off or the curve is pinned by then.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server's name.
	//   - proposed: the proposed curve.
	//   - reason: what learning found.
	//
	// Returns:
	//   - store.Revision: the revision.
	//   - bool: false when nothing was stored.
	//   - error: a curve the controller refuses or a failed statement.
	Learned(ctx context.Context, server string, proposed curve.Curve, reason string) (store.Revision, bool, error)
}

// Server is what learning needs of one server's configuration.
type Server struct {
	// Limits are its hard limits. A proposal keeps within them.
	Limits control.Limits

	// Interval is the time between its ticks.
	Interval time.Duration
}

// Servers says which servers there are and what learning needs of each.
type Servers interface {
	// Names returns every server's name.
	//
	// Returns:
	//   - []string: the names.
	Names() []string

	// Server returns what learning needs of a server.
	//
	// Parameters:
	//   - name: the server's name.
	//
	// Returns:
	//   - Server: the server's limits and interval.
	//   - bool: false for an unknown server.
	Server(name string) (Server, bool)
}

// Config is what a [Learner] needs.
type Config struct {
	// Ticks reads the ticks.
	Ticks Ticks

	// Curves reads and keeps the curves.
	Curves Curves

	// Log records what learning does.
	Log control.Logger

	// Now returns the current time.
	Now func() time.Time

	// Servers says which servers there are and what learning needs of each.
	Servers Servers

	// Target is the hottest a CPU should run in degrees Celsius.
	Target float64

	// Margin keeps predictions this far under the target.
	Margin float64

	// Step is the most a curve point moves in one proposal in percent.
	Step float64

	// Window is how far back the readings reach.
	Window time.Duration

	// MinWindows is the fewest steady windows a point needs to move.
	MinWindows int
}

// Learner proposes curves for the servers that learn.
type Learner struct {
	// cfg is the configuration.
	cfg Config
}

// Steady-state rules and the proposal's band. They describe how a server
// settles. No setting changes them.
const (
	// settle is how long after a fan change the readings still move.
	settle = 3 * time.Minute

	// least is the least a steady window lasts.
	least = 10 * time.Minute

	// gapTicks is how many intervals a pause may last within one window.
	gapTicks = 3

	// cpuSpread is the most the hottest CPU moves within a window.
	cpuSpread = 2

	// inletSpread is the most the inlet moves within a window.
	inletSpread = 1

	// wattsSpread is the most the power moves within a window as a share.
	wattsSpread = 0.1

	// band counts a window for a curve point within this many degrees.
	band = 2
)

// Log keys.
const (
	keyServer  = "server"
	keyError   = "error"
	keyWindows = "windows"
	keyReason  = "reason"
)

// New returns a learner.
//
// Parameters:
//   - cfg: what it uses and the learning settings.
//
// Returns:
//   - *Learner: the learner.
func New(cfg Config) *Learner {
	return &Learner{cfg: cfg}
}

// Learn proposes and keeps a curve for each server that learns. A server
// whose learning fails is logged. The others still learn.
//
// Parameters:
//   - ctx: cancellation.
func (l *Learner) Learn(ctx context.Context) {
	for _, name := range l.cfg.Servers.Names() {
		server, ok := l.cfg.Servers.Server(name)
		if !ok {
			continue
		}

		err := l.learnServer(ctx, name, server)
		if err != nil {
			l.cfg.Log.Warn(ctx, "Learning a server's curve failed", keyServer, name, keyError, err)
		}
	}
}

// Run learns every day at a time of day until ctx ends.
//
// Parameters:
//   - ctx: ends the schedule.
//   - at: the time of day learning runs.
//   - location: the time zone the time of day is in.
func (l *Learner) Run(ctx context.Context, at util.TimeOfDay, location *time.Location) {
	util.Daily(ctx, l.cfg.Now, location, func() (util.TimeOfDay, bool) { return at, true }, nil, l.Learn)
}

// learnServer proposes and keeps a curve for one server when it learns.
//
// Parameters:
//   - ctx: cancellation.
//   - name: the server's name.
//   - server: its configuration.
//
// Returns:
//   - error: a failed query or a proposal the curves refuse.
func (l *Learner) learnServer(ctx context.Context, name string, server Server) error {
	view, err := l.cfg.Curves.Get(ctx, name)
	if err != nil {
		return fmt.Errorf("read the curve: %w", err)
	}

	if !view.State.Learning || view.State.Pinned {
		return nil
	}

	now := l.cfg.Now()

	stored, err := l.cfg.Ticks.ControlTicks(ctx, store.Span{
		From: now.Add(-l.cfg.Window), To: now, Server: name, Limit: 0,
	})
	if err != nil {
		return fmt.Errorf("read the readings: %w", err)
	}

	if len(stored) == 0 {
		l.cfg.Log.Info(ctx, "Nothing to learn from: no readings with power while gpsu set the fans", keyServer, name)

		return nil
	}

	windows := Steady(ticksOf(stored), &SteadyRules{
		Settle: settle, Duration: least, Gap: gapTicks * server.Interval, CPUSpread: cpuSpread,
		InletSpread: inletSpread, WattsSpread: wattsSpread,
	})

	proposal, ok := Propose(view.Active, windows, Fit(windows, l.cfg.MinWindows), &Params{
		Target: l.cfg.Target, Margin: l.cfg.Margin, Step: l.cfg.Step, Band: band,
		MinPercent: server.Limits.MinPercent, MaxPercent: server.Limits.MaxPercent, MinWindows: l.cfg.MinWindows,
	})
	if !ok {
		l.cfg.Log.Info(ctx, "Learning proposes no change", keyServer, name, keyWindows, len(windows))

		return nil
	}

	reason := ReasonOf(&proposal, len(windows))

	_, kept, err := l.cfg.Curves.Learned(ctx, name, proposal.Curve, reason)
	if err != nil {
		return fmt.Errorf("keep the proposal: %w", err)
	}

	if kept {
		l.cfg.Log.Info(ctx, "Learned a new curve", keyServer, name, keyReason, reason)
	}

	return nil
}

// ReasonOf says what a proposal changes and why. Its revision records it.
//
// Parameters:
//   - proposal: the proposal.
//   - windows: how many steady windows it learned from.
//
// Returns:
//   - string: the reason.
func ReasonOf(proposal *Proposal, windows int) string {
	var (
		slower, faster   int
		slowest, fastest float64
		hottest          = math.Inf(-1)
	)

	for _, change := range proposal.Changes {
		if change.To < change.From {
			slower++

			slowest = max(slowest, change.From-change.To)
		} else {
			faster++

			fastest = max(fastest, change.To-change.From)
		}

		if !math.IsNaN(change.Predicted) {
			hottest = max(hottest, change.Predicted)
		}
	}

	sentences := []string{"Learned from " + strconv.Itoa(windows) + " steady windows."}

	if slower > 0 {
		sentences = append(sentences, points(slower)+" slower by up to "+percent(slowest)+".")
	}

	if faster > 0 {
		sentences = append(sentences, points(faster)+" faster by up to "+percent(fastest)+".")
	}

	if !math.IsInf(hottest, -1) {
		sentences = append(sentences, "The hottest CPU is predicted at "+oneDecimal(hottest)+" °C or less.")
	}

	return strings.Join(sentences, " ")
}

// ticksOf converts stored ticks for learning.
//
// Parameters:
//   - stored: the stored ticks.
//
// Returns:
//   - []Tick: the ticks.
func ticksOf(stored []store.Tick) []Tick {
	ticks := make([]Tick, 0, len(stored))
	for _, tick := range stored {
		ticks = append(ticks, Tick{
			Time: tick.Time, CPU: tick.CPUMax, Inlet: tick.Inlet, Watts: tick.PowerWatts, Control: tick.ControlTemp,
			Fan: tick.CommandPercent,
		})
	}

	return ticks
}

// points counts curve points such as "1 point" or "3 points".
//
// Parameters:
//   - count: how many.
//
// Returns:
//   - string: the count.
func points(count int) string {
	if count == 1 {
		return "1 point"
	}

	return strconv.Itoa(count) + " points"
}

// percent writes a speed change such as "2%".
//
// Parameters:
//   - value: the change in percent.
//
// Returns:
//   - string: the text.
func percent(value float64) string {
	return oneDecimal(value) + "%"
}

// oneDecimal writes a number with at most one decimal.
//
// Parameters:
//   - value: the number.
//
// Returns:
//   - string: the text.
func oneDecimal(value float64) string {
	return strconv.FormatFloat(math.Round(value*10)/10, 'f', -1, 64)
}
