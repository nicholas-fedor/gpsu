// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package retention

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

// Store keeps the retention in the settings table and records changes.
// [store.Store] implements it.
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

// Config is what a [Service] needs.
type Config struct {
	// Store keeps the retention.
	Store Store

	// Log records a retention that cannot be read and an audit entry that
	// cannot be written.
	Log control.Logger

	// Now returns the current time.
	Now func() time.Time
}

// Service keeps how long the history stays.
type Service struct {
	// cfg is what it needs.
	cfg Config

	// kept caches the retention, or is nil before it is read.
	kept atomic.Pointer[store.Retention]

	// mu serializes changes.
	mu sync.Mutex
}

// Choices are the retentions an admin may pick, shortest first.
type Choices struct {
	// Raw are how long every reading may stay.
	Raw []time.Duration

	// Rollup are how long the five-minute summaries may stay.
	Rollup []time.Duration
}

// Text is the retention as the settings table keeps it and the API sends it.
// Durations read like "336h".
type Text struct {
	// Raw is how long every reading stays.
	Raw string `json:"raw"`

	// Rollup is how long the five-minute summaries stay.
	Rollup string `json:"rollup"`
}

// Durations of the retention.
const (
	// day is a day.
	day = 24 * time.Hour

	// defaultRaw is how long every reading stays unless an admin changes it.
	defaultRaw = 14 * day

	// defaultRollup is how long the five-minute summaries stay unless an
	// admin changes it.
	defaultRollup = 400 * day
)

// Settings name, audit action, and log key.
const (
	// settingName names the setting that holds the retention.
	settingName = "history-retention"

	// actionSaved records a retention an admin saved.
	actionSaved = "history-retention-saved"

	// keyError is the log key of an error.
	keyError = "error"
)

// ErrInvalid reports a retention an admin may not set. Its message says what
// to fix.
var ErrInvalid = errors.New("retention: invalid retention")

// Choices of retention. The longest reading choice is no longer than the
// shortest summary choice. Summaries therefore always reach as far back as
// the readings.
var (
	// rawChoices are how long every reading may stay.
	rawChoices = []time.Duration{day, 3 * day, 7 * day, 14 * day, 30 * day, 60 * day, 90 * day}

	// rollupChoices are how long the five-minute summaries may stay.
	rollupChoices = []time.Duration{90 * day, 180 * day, 400 * day, 730 * day, 1825 * day}
)

// Default returns the retention before an admin sets one. Every reading
// stays 14 days. The five-minute summaries stay 400 days.
//
// Returns:
//   - [store.Retention]: the retention.
func Default() store.Retention {
	return store.Retention{Raw: defaultRaw, Rollup: defaultRollup}
}

// Offered returns the retentions an admin may pick.
//
// Returns:
//   - Choices: the choices.
func Offered() Choices {
	return Choices{Raw: slices.Clone(rawChoices), Rollup: slices.Clone(rollupChoices)}
}

// New returns a service.
//
// Parameters:
//   - cfg: what it needs.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	return &Service{cfg: cfg, kept: atomic.Pointer[store.Retention]{}, mu: sync.Mutex{}}
}

// Forget drops the cached retention after a restore replaced the settings.
func (s *Service) Forget() {
	s.kept.Store(nil)
}

// Retention returns the retention in force. A retention that was never set
// is the default one. A stored one that does not read is logged, and the
// default one applies.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - [store.Retention]: the retention.
//   - error: a failed query.
func (s *Service) Retention(ctx context.Context) (store.Retention, error) {
	cached := s.kept.Load()
	if cached != nil {
		return *cached, nil
	}

	kept := Default()

	value, err := s.cfg.Store.Setting(ctx, settingName)

	switch {
	case errors.Is(err, store.ErrNotFound):
	case err != nil:
		return store.Retention{}, fmt.Errorf("retention: %w", err)
	default:
		read, readErr := parse([]byte(value))
		if readErr != nil {
			s.cfg.Log.Warn(ctx, "The history retention does not read. The default applies", keyError, readErr)
		} else {
			kept = read
		}
	}

	s.kept.Store(&kept)

	return kept, nil
}

// Save replaces the retention. The writer deletes older history within the
// hour.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin's subject.
//   - kept: the retention.
//
// Returns:
//   - error: [ErrInvalid] saying what to fix, or a failed statement.
func (s *Service) Save(ctx context.Context, actor string, kept store.Retention) error {
	err := check(kept)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	value, _ := json.Marshal(TextOf(kept))

	err = s.cfg.Store.PutSetting(ctx, settingName, string(value), s.cfg.Now(), actor)
	if err != nil {
		return fmt.Errorf("retention: %w", err)
	}

	s.kept.Store(&kept)

	err = s.cfg.Store.Audit(ctx, store.Event{
		Time: s.cfg.Now(), ID: 0, Actor: actor, Action: actionSaved, Server: "",
		Detail: fmt.Sprintf("readings %s · summaries %s", days(kept.Raw), days(kept.Rollup)),
	})
	if err != nil {
		s.cfg.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}

	return nil
}

// TextOf writes a retention as text.
//
// Parameters:
//   - kept: the retention.
//
// Returns:
//   - Text: the retention as text.
func TextOf(kept store.Retention) Text {
	return Text{Raw: util.FormatDuration(kept.Raw), Rollup: util.FormatDuration(kept.Rollup)}
}

// Retention reads the retention the text holds.
//
// Returns:
//   - [store.Retention]: the retention.
//   - error: [ErrInvalid] for a duration that does not read.
func (t Text) Retention() (store.Retention, error) {
	raw, rawErr := time.ParseDuration(t.Raw)
	rollup, rollupErr := time.ParseDuration(t.Rollup)

	if rawErr != nil || rollupErr != nil {
		return store.Retention{}, refusal.Newf(ErrInvalid, "enter each retention as a duration such as 336h")
	}

	return store.Retention{Raw: raw, Rollup: rollup}, nil
}

// check reports a retention an admin may not set.
//
// Parameters:
//   - kept: the retention.
//
// Returns:
//   - error: [ErrInvalid] saying what to fix.
func check(kept store.Retention) error {
	if !slices.Contains(rawChoices, kept.Raw) {
		return refusal.Newf(ErrInvalid, "choose how long each reading stays from the list")
	}

	if !slices.Contains(rollupChoices, kept.Rollup) {
		return refusal.Newf(ErrInvalid, "choose how long the 5-minute summaries stay from the list")
	}

	return nil
}

// days names a whole number of days, such as "14 days".
//
// Parameters:
//   - duration: the duration.
//
// Returns:
//   - string: the name.
func days(duration time.Duration) string {
	return util.Counted(int(duration/day), "day")
}

// parse reads a stored retention and checks it.
//
// Parameters:
//   - value: the stored document.
//
// Returns:
//   - [store.Retention]: the retention.
//   - error: a document that does not read, or [ErrInvalid].
func parse(value []byte) (store.Retention, error) {
	var text Text

	err := json.Unmarshal(value, &text)
	if err != nil {
		return store.Retention{}, fmt.Errorf("retention: %w", err)
	}

	kept, err := text.Retention()
	if err == nil {
		err = check(kept)
	}

	return kept, err
}
