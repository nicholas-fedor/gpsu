// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package learn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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

// Store keeps the learning settings in the settings table and records
// changes. [store.Store] implements it.
type Store interface {
	// Setting returns the JSON document stored under a setting's name.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the setting's name.
	//
	// Returns:
	//   - string: the document.
	//   - error: [store.ErrNotFound] when it was never stored, or a failed
	//     query.
	Setting(ctx context.Context, name string) (string, error)

	// PutSetting stores a setting's JSON document.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the setting's name.
	//   - value: the document.
	//   - at: when it changed.
	//   - by: who changed it.
	//
	// Returns:
	//   - error: a failed statement.
	PutSetting(ctx context.Context, name, value string, at time.Time, by string) error

	// Audit records an event.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - event: the event.
	//
	// Returns:
	//   - error: a failed statement.
	Audit(ctx context.Context, event store.Event) error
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

	// Store keeps the learning settings.
	Store Store
}

// Learner proposes curves for the servers that learn. It keeps the learning
// settings.
type Learner struct {
	// cfg is what it uses.
	cfg Config

	// settings caches the settings, or is nil before they are read.
	settings atomic.Pointer[Settings]

	// changed tells the schedule of new settings.
	changed chan struct{}

	// mu serializes changes.
	mu sync.Mutex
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

// Settings name and audit action.
const (
	// settingName names the setting that holds the learning settings.
	settingName = "learning"

	// actionSaved records settings an admin saved.
	actionSaved = "learning-settings-saved"
)

// New returns a learner.
//
// Parameters:
//   - cfg: what it uses.
//
// Returns:
//   - *Learner: the learner.
func New(cfg Config) *Learner {
	return &Learner{
		cfg: cfg, settings: atomic.Pointer[Settings]{}, changed: make(chan struct{}, 1), mu: sync.Mutex{},
	}
}

// Forget drops the cached settings after a restore replaced them. The
// schedule then reads the restored time of day.
func (l *Learner) Forget() {
	l.settings.Store(nil)
	l.notify()
}

// Learn proposes and keeps a curve for each server that learns. A server
// whose learning fails is logged. The others still learn. Settings that
// cannot be read are logged, and nothing is learned.
//
// Parameters:
//   - ctx: cancellation.
func (l *Learner) Learn(ctx context.Context) {
	settings, err := l.Settings(ctx)
	if err != nil {
		l.cfg.Log.Warn(ctx, "Reading the learning settings failed. Nothing was learned", keyError, err)

		return
	}

	for _, name := range l.cfg.Servers.Names() {
		server, ok := l.cfg.Servers.Server(name)
		if !ok {
			continue
		}

		err := l.learnServer(ctx, name, server, &settings)
		if err != nil {
			l.cfg.Log.Warn(ctx, "Learning a server's curve failed", keyServer, name, keyError, err)
		}
	}
}

// Run learns every day at the settings' time of day until ctx ends. A new
// time of day applies at once. Settings that cannot be read are logged, and
// the default time of day applies until they read.
//
// Parameters:
//   - ctx: ends the schedule.
//   - location: the time zone the time of day is in.
func (l *Learner) Run(ctx context.Context, location *time.Location) {
	when := func() (util.TimeOfDay, bool) {
		settings, err := l.Settings(ctx)
		if err != nil {
			l.cfg.Log.Warn(ctx, "Reading the learning settings failed. The default time applies", keyError, err)

			settings = DefaultSettings()
		}

		return settings.At, true
	}

	util.Daily(ctx, l.cfg.Now, location, when, l.changed, l.Learn)
}

// SaveSettings replaces the learning settings. The schedule follows a new
// time of day at once.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin's subject.
//   - settings: the settings.
//
// Returns:
//   - error: [ErrInvalidSettings] saying what to fix, or a failed statement.
func (l *Learner) SaveSettings(ctx context.Context, actor string, settings Settings) error {
	err := settings.check()
	if err != nil {
		return err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	value, _ := json.Marshal(settings) //nolint:errchkjson // Settings hold only numbers and a time of day.

	err = l.cfg.Store.PutSetting(ctx, settingName, string(value), l.cfg.Now(), actor)
	if err != nil {
		return fmt.Errorf("learn: %w", err)
	}

	l.settings.Store(&settings)
	l.notify()

	err = l.cfg.Store.Audit(ctx, store.Event{
		Time: l.cfg.Now(), ID: 0, Actor: actor, Action: actionSaved, Server: "", Detail: settings.describe(),
	})
	if err != nil {
		l.cfg.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}

	return nil
}

// Settings returns the learning settings in force. Settings that were never
// set are the defaults. Stored settings that do not read are logged, and the
// defaults apply.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - Settings: the settings.
//   - error: a failed query.
func (l *Learner) Settings(ctx context.Context) (Settings, error) {
	cached := l.settings.Load()
	if cached != nil {
		return *cached, nil
	}

	settings := DefaultSettings()

	value, err := l.cfg.Store.Setting(ctx, settingName)

	switch {
	case errors.Is(err, store.ErrNotFound):
	case err != nil:
		return Settings{}, fmt.Errorf("learn: %w", err)
	default:
		var stored Settings

		err = json.Unmarshal([]byte(value), &stored)
		if err == nil {
			err = stored.check()
		}

		if err != nil {
			l.cfg.Log.Warn(ctx, "The learning settings do not read. The defaults apply", keyError, err)
		} else {
			settings = stored
		}
	}

	l.settings.Store(&settings)

	return settings, nil
}

// learnServer proposes and keeps a curve for one server when it learns.
//
// Parameters:
//   - ctx: cancellation.
//   - name: the server's name.
//   - server: its configuration.
//   - settings: the learning settings.
//
// Returns:
//   - error: a failed query or a proposal the curves refuse.
func (l *Learner) learnServer(ctx context.Context, name string, server Server, settings *Settings) error {
	view, err := l.cfg.Curves.Get(ctx, name)
	if err != nil {
		return fmt.Errorf("read the curve: %w", err)
	}

	if !view.State.Learning || view.State.Pinned {
		return nil
	}

	now := l.cfg.Now()

	stored, err := l.cfg.Ticks.ControlTicks(ctx, store.Span{
		From: now.Add(-settings.window()), To: now, Server: name, Limit: 0,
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

	proposal, ok := Propose(view.Active, windows, Fit(windows, settings.MinWindows), &Params{
		Target: settings.Target, Margin: settings.Margin, Step: settings.Step, Band: band,
		MinPercent: server.Limits.MinPercent, MaxPercent: server.Limits.MaxPercent, MinWindows: settings.MinWindows,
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

// notify tells the schedule of new settings. A change it has not read yet
// already wakes it.
func (l *Learner) notify() {
	select {
	case l.changed <- struct{}{}:
	default:
	}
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
