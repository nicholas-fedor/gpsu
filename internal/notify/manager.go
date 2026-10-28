// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Store keeps the targets and the policy.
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

	// NotificationTargets returns every target sorted by name.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []store.NotificationTarget: the targets.
	//   - error: a failed query.
	NotificationTargets(ctx context.Context) ([]store.NotificationTarget, error)

	// SaveNotificationTarget adds a target or replaces the one with its ID.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - target: the target.
	//
	// Returns:
	//   - error: a failed statement.
	SaveNotificationTarget(ctx context.Context, target *store.NotificationTarget) error

	// NotificationHistory returns the notifications before a time. The newest
	// come first.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - before: the time to page back from. The zero time means now.
	//   - limit: the most notifications to return.
	//
	// Returns:
	//   - []store.NotificationRecord: the notifications.
	//   - error: a failed query.
	NotificationHistory(ctx context.Context, before time.Time, limit int) ([]store.NotificationRecord, error)

	// DeleteNotificationTarget removes a target.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - id: the target.
	//
	// Returns:
	//   - error: [store.ErrNotFound] or a failed statement.
	DeleteNotificationTarget(ctx context.Context, id string) error
}

// Auditor records changes in the audit log.
type Auditor interface {
	// Audit records one event.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - event: the event.
	//
	// Returns:
	//   - error: a failed insert.
	Audit(ctx context.Context, event store.Event) error
}

// ManagerConfig is what a [Manager] works with.
type ManagerConfig struct {
	// Store keeps the targets set in the web UI.
	Store Store

	// Audit records each change.
	Audit Auditor

	// Notifier sends to the targets.
	Notifier *Notifier

	// Keys seal the URLs of targets set in the web UI. Without them, the
	// web UI cannot add or change targets.
	Keys *seal.Keyring

	// Log records failures to audit.
	Log Logger

	// Now returns the current time.
	Now func() time.Time
}

// Manager keeps the targets and where they may send. It keeps the notifier
// sending to them.
type Manager struct {
	// cfg is what the manager works with.
	cfg ManagerConfig

	// tested holds when each target was last sent a test. It is keyed by ID.
	tested map[string]time.Time

	// stored holds the targets set in the web UI sorted by name.
	stored []stored

	// policy limits where targets may send.
	policy Policy

	// mu serializes changes and guards the fields above.
	mu sync.Mutex
}

// View is a target as the web UI shows it. It never holds the URL.
type View struct {
	// Updated is when it last changed.
	Updated time.Time

	// ID identifies it.
	ID string

	// Name names it.
	Name string

	// Display is its URL without credentials such as "gotify://gotify.lan".
	Display string

	// UpdatedBy is who last changed it.
	UpdatedBy string

	// MinSeverity is the least urgent event it receives.
	MinSeverity Severity

	// Enabled lets it receive events.
	Enabled bool

	// NeedsURL marks a target whose URL no key opens. Its URL must be entered
	// again.
	NeedsURL bool
}

// Draft is a target as an admin enters it.
type Draft struct {
	// URL is the target's shoutrrr URL. Empty keeps the URL a target has.
	URL secret.Secret

	// Name names it.
	Name string

	// MinSeverity is the least urgent event it receives.
	MinSeverity Severity

	// Enabled lets it receive events.
	Enabled bool
}

// stored is a target set in the web UI.
type stored struct {
	// url is the opened URL, or "" when no key opens it.
	url secret.Secret
	// row is the stored row.
	row store.NotificationTarget
}

// Audit actions.
const (
	// ActionTargetCreated records a target added in the web UI.
	ActionTargetCreated = "notify-target-created"

	// ActionTargetChanged records a target changed in the web UI.
	ActionTargetChanged = "notify-target-changed"

	// ActionTargetDeleted records a target deleted in the web UI.
	ActionTargetDeleted = "notify-target-deleted"

	// ActionTargetTested records a test sent from the web UI.
	ActionTargetTested = "notify-target-tested"

	// ActionPolicyChanged records a new policy.
	ActionPolicyChanged = "notify-policy-changed"
)

// Manager limits.
const (
	// testEvery is the least time between two tests of one target.
	testEvery = 10 * time.Second

	// policySetting names the setting that holds the policy.
	policySetting = "notification-policy"

	// sealLabel starts the label a target's URL is sealed with.
	sealLabel = "gpsu notification target "
)

// Manager errors.
var (
	// ErrReadOnly reports a change while no key is configured.
	ErrReadOnly = errors.New("notify: targets cannot be changed without a notifications key")

	// ErrNotFound reports a target that does not exist.
	ErrNotFound = errors.New("notify: target not found")

	// ErrInvalid reports a change that cannot be made.
	ErrInvalid = errors.New("notify: invalid target")

	// ErrTooSoon reports a test sent too soon after the last one.
	ErrTooSoon = errors.New("notify: a test was sent less than 10 seconds ago")
)

// NewManager returns a manager. Call [Manager.Load] before using it.
//
// Parameters:
//   - cfg: what it works with.
//
// Returns:
//   - *Manager: the manager.
func NewManager(cfg ManagerConfig) *Manager {
	return &Manager{
		tested: map[string]time.Time{}, stored: nil, policy: DefaultPolicy(), cfg: cfg, mu: sync.Mutex{},
	}
}

// Create adds a target.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who adds it.
//   - draft: the target. Its URL is required.
//
// Returns:
//   - View: the target.
//   - error: [ErrReadOnly], [ErrInvalid], or a failed statement.
func (m *Manager) Create(ctx context.Context, actor string, draft *Draft) (View, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if draft.URL == "" {
		return View{}, refusal.Newf(ErrInvalid, "a URL is required")
	}

	added := stored{
		row: store.NotificationTarget{
			Updated: time.Time{}, ID: rand.Text(), Name: "", Display: "", KeyID: "", UpdatedBy: "", SealedURL: nil,
			MinSeverity: 0, Enabled: false,
		},
		url: "",
	}

	return m.save(ctx, actor, &added, draft, ActionTargetCreated)
}

// Delete removes a target set in the web UI.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who removes it.
//   - id: the target.
//
// Returns:
//   - error: [ErrReadOnly], [ErrNotFound], [ErrInvalid] for a target from
//     the configuration file, or a failed statement.
func (m *Manager) Delete(ctx context.Context, actor, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	index, err := m.find(id)
	if err != nil {
		return err
	}

	removed := m.stored[index]

	err = m.cfg.Store.DeleteNotificationTarget(ctx, id)
	if err != nil {
		return fmt.Errorf("notify: %w", err)
	}

	m.stored = slices.Delete(m.stored, index, index+1)
	m.audit(ctx, actor, ActionTargetDeleted, removed.row.Name+" ("+removed.row.Display+")")

	return m.apply()
}

// Editable reports whether the web UI may add and change targets. That needs
// a notifications key.
//
// Returns:
//   - bool: true with a key.
func (m *Manager) Editable() bool {
	return m.cfg.Keys != nil
}

// History returns the notifications sent before a time. The newest come
// first. Each one carries what became of it at each target.
//
// Parameters:
//   - ctx: cancellation.
//   - before: the time to page back from. The zero time means now.
//   - limit: the most notifications to return.
//
// Returns:
//   - []Record: the notifications.
//   - error: a failed query or a record that does not decode.
func (m *Manager) History(ctx context.Context, before time.Time, limit int) ([]Record, error) {
	stored, err := m.cfg.Store.NotificationHistory(ctx, before, limit)
	if err != nil {
		return nil, fmt.Errorf("notify: %w", err)
	}

	records := make([]Record, 0, len(stored))

	for i := range stored {
		record, err := recordOf(&stored[i])
		if err != nil {
			return nil, err
		}

		records = append(records, record)
	}

	return records, nil
}

// List returns every target in name order.
//
// Returns:
//   - []View: the targets.
func (m *Manager) List() []View {
	m.mu.Lock()
	defer m.mu.Unlock()

	views := make([]View, 0, len(m.stored))

	for _, target := range m.stored {
		views = append(views, viewOf(&target))
	}

	return views
}

// Load reads the policy and the targets and starts sending to them. A target
// whose URL no key opens is kept but receives nothing. One sealed under a
// previous key is sealed again under the current one. A stored policy that
// does not read is logged, and the default policy applies.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a failed query or a target that cannot be used.
func (m *Manager) Load(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	err := m.loadPolicy(ctx)
	if err != nil {
		return err
	}

	rows, err := m.cfg.Store.NotificationTargets(ctx)
	if err != nil {
		return fmt.Errorf("notify: %w", err)
	}

	m.stored = make([]stored, 0, len(rows))

	for _, row := range rows {
		target := stored{row: row, url: ""}

		if m.cfg.Keys != nil {
			target.url, err = m.cfg.Keys.Open(row.KeyID, row.SealedURL, sealLabel+row.ID)
			if err != nil {
				target.url = ""
			}
		}

		if target.url != "" && row.KeyID != m.cfg.Keys.Current() {
			target.row.SealedURL, target.row.KeyID = m.cfg.Keys.Seal(target.url, sealLabel+row.ID)

			err = m.cfg.Store.SaveNotificationTarget(ctx, &target.row)
			if err != nil {
				return fmt.Errorf("notify: seal %s again: %w", row.Name, err)
			}
		}

		m.stored = append(m.stored, target)
	}

	return m.apply()
}

// Policy returns where targets may send.
//
// Returns:
//   - Policy: the policy.
func (m *Manager) Policy() Policy {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.policy
}

// SavePolicy replaces where targets may send. Every target sends under it at
// once.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who changes it.
//   - policy: the policy. Its loopback permission is ignored.
//
// Returns:
//   - error: [ErrInvalid] for a service shoutrrr lacks or a target the
//     policy would refuse, or a failed statement.
func (m *Manager) SavePolicy(ctx context.Context, actor string, policy Policy) error {
	err := policy.check()
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	policy.AllowLoopback = m.policy.AllowLoopback

	for _, target := range m.stored {
		if target.url == "" {
			continue
		}

		err = Validate(Target{URL: target.url, Name: target.row.Name, MinSeverity: SeverityInfo}, policy)
		if err != nil {
			return refusal.Newf(ErrInvalid, "change or delete %s first, since its service would not be allowed",
				target.row.Name)
		}
	}

	value, _ := json.Marshal(policy)

	err = m.cfg.Store.PutSetting(ctx, policySetting, string(value), m.cfg.Now(), actor)
	if err != nil {
		return fmt.Errorf("notify: %w", err)
	}

	m.policy = policy
	m.audit(ctx, actor, ActionPolicyChanged, policy.describe())

	return m.apply()
}

// Test sends a test to a target before or after it is saved. A draft with a
// URL is tested as typed and nothing is stored. A draft without one tests
// the saved URL of the target id names. A second test of the same target
// within ten seconds is refused. So is a second test of an unsaved URL by
// the same actor.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - actor: who sends it.
//   - id: the saved target, or "" for a URL not saved yet.
//   - draft: the target as entered. Only its URL and name are used. Its name
//     falls back to the saved target's.
//
// Returns:
//   - string: where the test went, such as "gotify://gotify.lan". It never
//     holds credentials.
//   - error: [ErrNotFound], [ErrTooSoon], [ErrInvalid] for a URL that is
//     missing, refused, or must be entered again, or the send's failure.
//     The failure never holds the URL.
func (m *Manager) Test(ctx context.Context, actor, id string, draft *Draft) (string, error) {
	target, err := m.testTarget(actor, id, draft)
	if err != nil {
		return "", err
	}

	shown := display(target.URL)

	err = m.cfg.Notifier.Send(ctx, target, &Event{
		id: "", Time: m.cfg.Now(), Server: "", Title: "gpsu test notification", Link: "", Severity: SeverityInfo,
		Message: "Sent from the web UI by " + actor + ".",
	})

	m.mu.Lock()
	m.audit(ctx, actor, ActionTargetTested, target.Name+" ("+shown+")")
	m.mu.Unlock()

	return shown, err
}

// Update changes a target set in the web UI. An empty URL keeps its URL.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who changes it.
//   - id: the target.
//   - draft: the change.
//
// Returns:
//   - View: the target.
//   - error: [ErrReadOnly], [ErrNotFound], [ErrInvalid], or a failed
//     statement.
func (m *Manager) Update(ctx context.Context, actor, id string, draft *Draft) (View, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	index, err := m.find(id)
	if err != nil {
		return View{}, err
	}

	changed := m.stored[index]

	return m.save(ctx, actor, &changed, draft, ActionTargetChanged)
}

// apply sends to each enabled target whose URL opened under the policy. The
// caller holds m.mu.
//
// Returns:
//   - error: a target that cannot be used.
func (m *Manager) apply() error {
	targets := make([]Target, 0, len(m.stored))

	for _, target := range m.stored {
		if target.row.Enabled && target.url != "" {
			targets = append(targets, Target{
				URL: target.url, Name: target.row.Name, MinSeverity: Severity(target.row.MinSeverity),
			})
		}
	}

	return m.cfg.Notifier.Set(targets, m.policy)
}

// audit records a change and logs a failure to record it. The caller holds
// m.mu.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who made it.
//   - action: what it was.
//   - detail: the target's name and display form. It never holds the URL.
func (m *Manager) audit(ctx context.Context, actor, action, detail string) {
	err := m.cfg.Audit.Audit(ctx, store.Event{
		Time: m.cfg.Now(), Actor: actor, Action: action, Server: "", Detail: detail, ID: 0,
	})
	if err != nil {
		m.cfg.Log.Warn(ctx, "Recording a notification change failed", keyError, err)
	}
}

// check validates a draft for a target. Its name must be its own.
//
// Parameters:
//   - target: the target as it is.
//   - draft: the change.
//   - address: the URL it will have.
//
// Returns:
//   - error: [ErrInvalid] describing the first problem.
func (m *Manager) check(target *stored, draft *Draft, address secret.Secret) error {
	err := m.checkName(target, strings.TrimSpace(draft.Name))
	if err != nil {
		return err
	}

	switch {
	case address == "" && draft.Enabled:
		return refusal.Newf(ErrInvalid, "enter the URL again, since no key opens it")
	case draft.MinSeverity < SeverityInfo || draft.MinSeverity > SeverityCritical:
		return refusal.Wrap(ErrInvalid, "choose the minimum severity from the list", ErrSeverity)
	case address == "":
		return nil
	default:
	}

	err = Validate(Target{URL: address, Name: draft.Name, MinSeverity: draft.MinSeverity}, m.policy)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	return nil
}

// checkName checks that a target's name is given and is its own.
//
// Parameters:
//   - target: the target as it is.
//   - name: the name it will have.
//
// Returns:
//   - error: [ErrInvalid] for an empty name or one another target has.
func (m *Manager) checkName(target *stored, name string) error {
	switch {
	case name == "":
		return refusal.Newf(ErrInvalid, "a name is required")
	case slices.ContainsFunc(m.stored, func(other stored) bool {
		return other.row.Name == name && other.row.ID != target.row.ID
	}):
		return refusal.Newf(ErrInvalid, "a target named %q exists", name)
	default:
		return nil
	}
}

// fillSaved fills in what a test leaves out from the saved target. The
// caller holds m.mu.
//
// Parameters:
//   - id: the saved target.
//   - target: the target as entered. Its empty URL and name are filled in.
//
// Returns:
//   - error: [ErrNotFound] for no such target.
func (m *Manager) fillSaved(id string, target *Target) error {
	index := slices.IndexFunc(m.stored, func(one stored) bool { return one.row.ID == id })
	if index < 0 {
		return ErrNotFound
	}

	if target.URL == "" {
		target.URL = m.stored[index].url
	}

	if target.Name == "" {
		target.Name = m.stored[index].row.Name
	}

	return nil
}

// find returns the index of a target set in the web UI. The caller holds
// m.mu.
//
// Parameters:
//   - id: the target.
//
// Returns:
//   - int: its index.
//   - error: [ErrReadOnly] without a key, or [ErrNotFound].
func (m *Manager) find(id string) (int, error) {
	if m.cfg.Keys == nil {
		return 0, ErrReadOnly
	}

	index := slices.IndexFunc(m.stored, func(target stored) bool { return target.row.ID == id })
	if index < 0 {
		return 0, ErrNotFound
	}

	return index, nil
}

// loadPolicy reads the policy. The notifier's loopback permission carries
// over. The caller holds m.mu.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a failed query.
func (m *Manager) loadPolicy(ctx context.Context) error {
	m.policy = DefaultPolicy()

	m.cfg.Notifier.mu.Lock()

	m.policy.AllowLoopback = m.cfg.Notifier.policy.AllowLoopback
	m.cfg.Notifier.mu.Unlock()

	value, err := m.cfg.Store.Setting(ctx, policySetting)

	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil
	case err != nil:
		return fmt.Errorf("notify: %w", err)
	default:
	}

	var read Policy

	err = json.Unmarshal([]byte(value), &read)
	if err == nil {
		err = read.check()
	}

	if err != nil {
		m.cfg.Log.Warn(ctx, "The notification policy does not read. The default policy applies", keyError, err)

		return nil
	}

	read.AllowLoopback = m.policy.AllowLoopback
	m.policy = read

	return nil
}

// save checks a draft and seals its URL. It stores the draft and starts
// sending to it. The caller holds m.mu.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who makes the change.
//   - target: the target as it is. It is changed in place.
//   - draft: the change.
//   - action: the audit action.
//
// Returns:
//   - View: the target.
//   - error: [ErrReadOnly], [ErrInvalid], or a failed statement.
func (m *Manager) save(ctx context.Context, actor string, target *stored, draft *Draft, action string) (View, error) {
	if m.cfg.Keys == nil {
		return View{}, ErrReadOnly
	}

	address := target.url
	if draft.URL != "" {
		address = draft.URL
	}

	err := m.check(target, draft, address)
	if err != nil {
		return View{}, err
	}

	target.url = address
	target.row.Name, target.row.Enabled = strings.TrimSpace(draft.Name), draft.Enabled
	target.row.MinSeverity, target.row.Updated, target.row.UpdatedBy = int(draft.MinSeverity), m.cfg.Now(), actor

	if address != "" {
		target.row.Display = display(address)
		target.row.SealedURL, target.row.KeyID = m.cfg.Keys.Seal(address, sealLabel+target.row.ID)
	}

	err = m.cfg.Store.SaveNotificationTarget(ctx, &target.row)
	if err != nil {
		return View{}, fmt.Errorf("notify: %w", err)
	}

	index := slices.IndexFunc(m.stored, func(other stored) bool { return other.row.ID == target.row.ID })
	if index < 0 {
		m.stored = append(m.stored, *target)
	} else {
		m.stored[index] = *target
	}

	slices.SortFunc(m.stored, func(a, b stored) int { return strings.Compare(a.row.Name, b.row.Name) })
	m.audit(ctx, actor, action, target.row.Name+" ("+target.row.Display+")")

	return viewOf(target), m.apply()
}

// testTarget finds the target a test sends to and spends its test
// allowance. A saved target's allowance is its own. An unsaved URL spends
// the actor's.
//
// Parameters:
//   - actor: who sends the test.
//   - id: the saved target, or "".
//   - draft: the target as entered.
//
// Returns:
//   - Target: the target.
//   - error: [ErrNotFound], [ErrTooSoon], or [ErrInvalid] for a URL that is
//     missing, refused, or no key opens.
func (m *Manager) testTarget(actor, id string, draft *Draft) (Target, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	target := Target{URL: draft.URL, Name: strings.TrimSpace(draft.Name), MinSeverity: SeverityInfo}
	allowance := "unsaved " + actor

	if id != "" {
		err := m.fillSaved(id, &target)
		if err != nil {
			return Target{}, err
		}

		allowance = id
	}

	switch {
	case target.URL == "" && id != "":
		return Target{}, refusal.Newf(ErrInvalid, "enter the URL again, since no key opens it")
	case target.URL == "":
		return Target{}, refusal.Newf(ErrInvalid, "enter a URL to test")
	case target.Name == "":
		target.Name = "unsaved target"
	default:
	}

	err := Validate(target, m.policy)
	if err != nil {
		return Target{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	if m.cfg.Now().Sub(m.tested[allowance]) < testEvery {
		return Target{}, ErrTooSoon
	}

	m.tested[allowance] = m.cfg.Now()

	return target, nil
}

// display returns a URL without its credentials: the scheme and the host.
//
// Parameters:
//   - raw: the URL.
//
// Returns:
//   - string: the scheme and host, or the scheme alone when there is no host.
func display(raw secret.Secret) string {
	parsed, err := url.Parse(raw.Reveal())
	if err != nil {
		return "unreadable URL"
	}

	return parsed.Scheme + "://" + parsed.Hostname()
}

// viewOf returns a stored target as the web UI shows it.
//
// Parameters:
//   - target: the target.
//
// Returns:
//   - View: the view.
func viewOf(target *stored) View {
	return View{
		Updated: target.row.Updated, ID: target.row.ID, Name: target.row.Name, Display: target.row.Display,
		UpdatedBy: target.row.UpdatedBy, MinSeverity: Severity(target.row.MinSeverity), Enabled: target.row.Enabled,
		NeedsURL: target.url == "",
	}
}
