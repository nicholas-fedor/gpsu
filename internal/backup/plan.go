// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Settings keeps the plan in the settings table. [store.Store] implements
// it.
type Settings interface {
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
}

// Plan is when the daily backup runs and how many backups stay.
type Plan struct {
	// At is the time of day of the daily backup.
	At util.TimeOfDay `json:"at"`

	// Keep is how many backups stay. Older ones are deleted.
	Keep int `json:"keep"`

	// Daily reports a daily backup. Without one, backups are made only by
	// hand and before a restore or an upgrade.
	Daily bool `json:"daily"`
}

// PlannerConfig is what a [Planner] needs.
type PlannerConfig struct {
	// Store keeps the plan.
	Store Settings

	// Audit records changes to the plan.
	Audit Auditor

	// Log records a plan that cannot be read and an audit entry that cannot
	// be written.
	Log control.Logger

	// Now returns the current time.
	Now func() time.Time
}

// Planner keeps the plan an admin sets.
type Planner struct {
	// cfg is what it needs.
	cfg PlannerConfig

	// plan caches the plan, or is nil before it is read.
	plan atomic.Pointer[Plan]

	// changed tells the schedule of a new plan.
	changed chan struct{}

	// mu serializes changes.
	mu sync.Mutex
}

// Settings name and audit action of the plan.
const (
	// planSetting names the setting that holds the plan.
	planSetting = "backup-plan"

	// actionPlanSaved records a plan an admin saved.
	actionPlanSaved = "backup-plan-saved"
)

// The default plan.
const (
	// defaultHour is the hour of the daily backup, 03:00.
	defaultHour = 3

	// defaultKeep is how many backups stay.
	defaultKeep = 14
)

// ErrInvalidPlan reports a plan an admin may not set. Its message says what
// to fix.
var ErrInvalidPlan = errors.New("backup: invalid plan")

// keepChoices are how many backups an admin may keep.
var keepChoices = []int{3, 7, 14, 30, 60, 90}

// DefaultPlan returns the plan before an admin sets one. It backs up daily
// at 03:00 and keeps 14 backups.
//
// Returns:
//   - Plan: the plan.
func DefaultPlan() Plan {
	return Plan{At: util.TimeOfDay{Hour: defaultHour, Minute: 0}, Keep: defaultKeep, Daily: true}
}

// KeepChoices returns how many backups an admin may keep, fewest first.
//
// Returns:
//   - []int: the choices.
func KeepChoices() []int {
	return slices.Clone(keepChoices)
}

// NewPlanner returns a planner.
//
// Parameters:
//   - cfg: what it needs.
//
// Returns:
//   - *Planner: the planner.
func NewPlanner(cfg PlannerConfig) *Planner {
	return &Planner{cfg: cfg, plan: atomic.Pointer[Plan]{}, changed: make(chan struct{}, 1), mu: sync.Mutex{}}
}

// Changed tells of a new plan. [Service.Run] waits on it.
//
// Returns:
//   - <-chan struct{}: receives after each change.
func (p *Planner) Changed() <-chan struct{} {
	return p.changed
}

// Forget drops the cached plan after a restore replaced the settings. The
// schedule then reads the restored plan.
func (p *Planner) Forget() {
	p.plan.Store(nil)
	p.notify()
}

// Plan returns the plan in force. A plan that was never set is the default
// one. A stored plan that does not read is logged, and the default one
// applies.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - Plan: the plan.
//   - error: a failed query.
func (p *Planner) Plan(ctx context.Context) (Plan, error) {
	cached := p.plan.Load()
	if cached != nil {
		return *cached, nil
	}

	plan := DefaultPlan()

	value, err := p.cfg.Store.Setting(ctx, planSetting)

	switch {
	case errors.Is(err, store.ErrNotFound):
	case err != nil:
		return Plan{}, fmt.Errorf("backup: %w", err)
	default:
		var stored Plan

		err = json.Unmarshal([]byte(value), &stored)
		if err == nil {
			err = stored.check()
		}

		if err != nil {
			p.cfg.Log.Warn(ctx, "The backup plan does not read. The default plan applies", keyError, err)
		} else {
			plan = stored
		}
	}

	p.plan.Store(&plan)

	return plan, nil
}

// Save replaces the plan. The schedule follows it at once.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin's subject.
//   - plan: the plan.
//
// Returns:
//   - error: [ErrInvalidPlan] saying what to fix, or a failed statement.
func (p *Planner) Save(ctx context.Context, actor string, plan Plan) error {
	err := plan.check()
	if err != nil {
		return err
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	value, err := json.Marshal(plan)
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}

	err = p.cfg.Store.PutSetting(ctx, planSetting, string(value), p.cfg.Now(), actor)
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}

	p.plan.Store(&plan)
	p.notify()

	err = p.cfg.Audit.Audit(ctx, store.Event{
		Time: p.cfg.Now(), ID: 0, Actor: actor, Action: actionPlanSaved, Server: "", Detail: plan.describe(),
	})
	if err != nil {
		p.cfg.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}

	return nil
}

// notify tells the schedule of a change. A change it has not read yet
// already wakes it.
func (p *Planner) notify() {
	select {
	case p.changed <- struct{}{}:
	default:
	}
}

// check reports a plan an admin may not set.
//
// Returns:
//   - error: [ErrInvalidPlan] saying what to fix.
func (p *Plan) check() error {
	if !slices.Contains(keepChoices, p.Keep) {
		return refusal.Newf(ErrInvalidPlan, "choose how many backups to keep from the list")
	}

	return nil
}

// describe says what the plan is for the audit log, such as "daily at
// 03:00 · keep 14".
//
// Returns:
//   - string: the description.
func (p *Plan) describe() string {
	if !p.Daily {
		return fmt.Sprintf("no daily backup · keep %d", p.Keep)
	}

	return fmt.Sprintf("daily at %s · keep %d", p.At, p.Keep)
}
