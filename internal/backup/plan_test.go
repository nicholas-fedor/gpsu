// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// settings keeps settings in memory. Its reads can be made to fail.
type settings struct {
	// values are the settings by name.
	values map[string]string

	// failing makes every read fail.
	failing bool

	// mu guards the fields.
	mu sync.Mutex
}

// discardAudit drops audit events.
type discardAudit struct{}

// events keeps the audit events it is given.
type events struct {
	// kept are the events.
	kept []store.Event
}

// memorySettings returns settings with nothing in them.
//
// Returns:
//   - *settings: the settings.
func memorySettings() *settings {
	return &settings{values: map[string]string{}, failing: false, mu: sync.Mutex{}}
}

// PutSetting keeps a setting.
//
// Parameters:
//   - name: the setting's name.
//   - value: the document.
//
// Returns:
//   - error: nil.
func (s *settings) PutSetting(_ context.Context, name, value string, _ time.Time, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.values[name] = value

	return nil
}

// Setting returns a setting.
//
// Parameters:
//   - name: the setting's name.
//
// Returns:
//   - string: the document.
//   - error: [store.ErrNotFound] for a setting never kept, or a failure
//     while the settings are failing.
func (s *settings) Setting(_ context.Context, name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.failing {
		return "", errors.New("database gone")
	}

	value, ok := s.values[name]
	if !ok {
		return "", store.ErrNotFound
	}

	return value, nil
}

// Audit drops an event.
//
// Returns:
//   - error: nil.
func (discardAudit) Audit(context.Context, store.Event) error {
	return nil
}

// Audit keeps an event.
//
// Parameters:
//   - event: the event.
//
// Returns:
//   - error: nil.
func (e *events) Audit(_ context.Context, event store.Event) error {
	e.kept = append(e.kept, event)

	return nil
}

// TestPlanner covers the plan an admin sets. Before any, the default plan
// applies. A saved plan applies at once and after a restart. It wakes the
// schedule. The audit log records it.
func TestPlanner(t *testing.T) {
	t.Parallel()

	stored, audit := memorySettings(), &events{kept: nil}
	planner := NewPlanner(PlannerConfig{Store: stored, Audit: audit, Log: discard{}, Now: time.Now})

	plan, err := planner.Plan(t.Context())
	require.NoError(t, err)
	assert.Equal(t, DefaultPlan(), plan)

	saved := Plan{At: util.TimeOfDay{Hour: 1, Minute: 30}, Keep: 30, Daily: false}
	require.NoError(t, planner.Save(t.Context(), "nick", saved))

	select {
	case <-planner.Changed():
	default:
		assert.Fail(t, "a saved plan wakes the schedule")
	}

	plan, err = planner.Plan(t.Context())
	require.NoError(t, err)
	assert.Equal(t, saved, plan)

	restarted := NewPlanner(PlannerConfig{Store: stored, Audit: audit, Log: discard{}, Now: time.Now})

	plan, err = restarted.Plan(t.Context())
	require.NoError(t, err)
	assert.Equal(t, saved, plan, "the plan survives a restart")

	require.Len(t, audit.kept, 1)
	assert.Equal(t, "backup-plan-saved", audit.kept[0].Action)
	assert.Equal(t, "no daily backup · keep 30", audit.kept[0].Detail)

	require.NoError(t, planner.Save(t.Context(), "nick", DefaultPlan()))
	assert.Equal(t, "daily at 03:00 · keep 14", audit.kept[1].Detail)
}

// TestPlannerRefuses covers a number kept that is not a choice. It is
// refused and the plan stays as it was.
func TestPlannerRefuses(t *testing.T) {
	t.Parallel()

	planner := NewPlanner(PlannerConfig{Store: memorySettings(), Audit: discardAudit{}, Log: discard{}, Now: time.Now})

	refused := DefaultPlan()
	refused.Keep = 5
	require.ErrorIs(t, planner.Save(t.Context(), "nick", refused), ErrInvalidPlan)

	plan, err := planner.Plan(t.Context())
	require.NoError(t, err)
	assert.Equal(t, DefaultPlan(), plan)
	assert.Equal(t, []int{3, 7, 14, 30, 60, 90}, KeepChoices())
}

// TestPlannerReads covers a stored plan that does not read and a failed
// query. The first is logged and the default plan applies. The second is
// an error. After a restore, Forget reads the plan again and wakes the
// schedule.
func TestPlannerReads(t *testing.T) {
	t.Parallel()

	stored, log := memorySettings(), &counter{}
	planner := NewPlanner(PlannerConfig{Store: stored, Audit: discardAudit{}, Log: log, Now: time.Now})

	stored.values[planSetting] = `{"at":"noon","keep":14,"daily":true}`

	plan, err := planner.Plan(t.Context())
	require.NoError(t, err)
	assert.Equal(t, DefaultPlan(), plan)
	assert.Equal(t, int32(1), log.warnings.Load())

	stored.values[planSetting] = `{"at":"05:00","keep":7,"daily":true}`
	planner.Forget()

	select {
	case <-planner.Changed():
	default:
		assert.Fail(t, "a restore wakes the schedule")
	}

	plan, err = planner.Plan(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Plan{At: util.TimeOfDay{Hour: 5, Minute: 0}, Keep: 7, Daily: true}, plan)

	stored.failing = true
	planner.Forget()

	_, err = planner.Plan(t.Context())
	require.Error(t, err)
}
