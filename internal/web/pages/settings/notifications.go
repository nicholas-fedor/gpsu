// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/util"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/credentials"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// Notifications keeps the notification targets, their history, and where
// they may send. [notify.Manager] implements it.
type Notifications interface {
	// Create adds a target.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - draft: the target.
	//
	// Returns:
	//   - notify.View: the target.
	//   - error: [notify.ErrReadOnly], [notify.ErrInvalid], or a failed
	//     statement.
	Create(ctx context.Context, actor string, draft *notify.Draft) (notify.View, error)

	// Delete removes a target.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - id: the target.
	//
	// Returns:
	//   - error: [notify.ErrNotFound], [notify.ErrInvalid], or a failed
	//     statement.
	Delete(ctx context.Context, actor, id string) error

	// Editable reports whether targets may be added and changed.
	//
	// Returns:
	//   - bool: true with a notifications key.
	Editable() bool

	// History returns the notifications sent before a time with the newest
	// first.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - before: the time to page back from. The zero time means now.
	//   - limit: the most notifications to return.
	//
	// Returns:
	//   - []notify.Record: the notifications.
	//   - error: a failed query.
	History(ctx context.Context, before time.Time, limit int) ([]notify.Record, error)

	// List returns every target.
	//
	// Returns:
	//   - []notify.View: the targets.
	List() []notify.View

	// Policy returns where targets may send.
	//
	// Returns:
	//   - notify.Policy: the policy.
	Policy() notify.Policy

	// SavePolicy replaces where targets may send.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - policy: the policy.
	//
	// Returns:
	//   - error: [notify.ErrInvalid], or a failed statement.
	SavePolicy(ctx context.Context, actor string, policy notify.Policy) error

	// Test sends a test to a target before or after it is saved.
	//
	// Parameters:
	//   - ctx: cancellation and deadline.
	//   - actor: the admin.
	//   - id: the saved target, or "" for a URL not saved yet.
	//   - draft: the target as entered. Without a URL, the saved URL is
	//     tested.
	//
	// Returns:
	//   - string: where the test went without credentials.
	//   - error: [notify.ErrNotFound], [notify.ErrTooSoon],
	//     [notify.ErrInvalid], or the send's failure.
	Test(ctx context.Context, actor, id string, draft *notify.Draft) (string, error)

	// Update changes a target.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - id: the target.
	//   - draft: the change. An empty URL keeps the target's URL.
	//
	// Returns:
	//   - notify.View: the target.
	//   - error: [notify.ErrReadOnly], [notify.ErrNotFound],
	//     [notify.ErrInvalid], or a failed statement.
	Update(ctx context.Context, actor, id string, draft *notify.Draft) (notify.View, error)
}

// historyRows is how many notifications a page of the history shows.
const historyRows = 10

// notificationNotices confirm each change after the page is drawn again.
var notificationNotices = map[string]string{
	"created": "Target added.",
	"changed": "Target saved.",
	"deleted": "Target deleted.",
	"tested":  "Test notification sent.",
	"policy":  "Delivery rules saved.",
}

// severityTones are how each severity reads.
var severityTones = map[notify.Severity]ui.Tone{
	notify.SeverityInfo: ui.ToneNormal, notify.SeverityWarning: ui.ToneWarn, notify.SeverityCritical: ui.ToneCritical,
}

// events are the events gpsu sends. The most urgent comes first.
var events = []settingsUI.EventRow{
	{Event: "A temperature limit hands a server's fans to the iDRAC", Severity: criticalLabel, Tone: ui.ToneCritical},
	{Event: "A server's fan control stops responding", Severity: criticalLabel, Tone: ui.ToneCritical},
	{
		Event: "Sensors fail and the fans can't be handed back to the iDRAC", Severity: criticalLabel,
		Tone: ui.ToneCritical,
	},
	{Event: "Fans not handed back when gpsu stops", Severity: criticalLabel, Tone: ui.ToneCritical},
	{Event: "A server's sensors fail to read twice in a row", Severity: "Warning", Tone: ui.ToneWarn},
	{Event: "A scheduled backup fails", Severity: "Warning", Tone: ui.ToneWarn},
	{Event: "A recovery, an expired override, or gpsu starting or stopping", Severity: "Info", Tone: ui.ToneNormal},
}

// createTarget adds a target from the form.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to write or redirect.
func (s *Page) createTarget(c fiber.Ctx) error {
	draft, problem := draftOf(c)
	if problem == "" {
		_, err := s.deps.Notifications.Create(c.Context(), authz.CallerOf(c).User.Subject, &draft)
		if err == nil {
			return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/notifications?done=created")
		}

		problem, err = targetProblem(err)
		if err != nil {
			return err
		}
	}

	return s.drawNotifications(c, fiber.StatusBadRequest, "", problem, editorOf("", &draft, false))
}

// deleteTarget removes a target.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a target that does not exist, a failed statement, or
//     a failure to write or redirect.
func (s *Page) deleteTarget(c fiber.Ctx) error {
	err := s.deps.Notifications.Delete(c.Context(), authz.CallerOf(c).User.Subject, c.Params("id"))
	if errors.Is(err, notify.ErrNotFound) {
		return fiber.ErrNotFound
	}

	if err != nil {
		problem, failure := targetProblem(err)
		if failure != nil {
			return failure
		}

		return s.drawNotifications(c, fiber.StatusBadRequest, "", problem, nil)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/notifications?done=deleted")
}

// drawNotifications writes the Notifications page. ?edit= opens a target in the
// editor. Its value "new" opens a new one. ?delete= asks to confirm deleting
// one. ?before= pages back through the history.
//
// Parameters:
//   - c: the request.
//   - status: the response's status code.
//   - notice: confirms a change, or is "".
//   - problem: explains a change that failed, or is "".
//   - editing: the editor as a failed change left it, or nil for the query's.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) drawNotifications(
	c fiber.Ctx, status int, notice, problem string, editing *settingsUI.Editor,
) error {
	view, err := s.deps.Frame.Page(c, "Settings", "settings")
	if err != nil {
		return err
	}

	page := settingsUI.Notifications{
		Editor: nil, Deleting: nil, Notice: notice, Error: problem, CSRFToken: view.Shell.CSRFToken, KeyLine: "",
		Counts: "", Older: "", Tabs: tabsOf("notifications"), Targets: nil, History: nil, Events: events,
		Rules: rulesOf(s.deps.Notifications.Policy()), Editable: s.deps.Notifications.Editable(),
	}

	targets := s.deps.Notifications.List()

	page.Targets, page.Counts = rowsOf(targets), countsOf(targets)

	page.KeyLine = "Adding targets needs gpsu's seal key."
	if page.Editable {
		page.KeyLine = "Target URLs are encrypted with the seal key."
	}

	page.History, page.Older, err = s.history(c, &view.Preferences)
	if err != nil {
		return err
	}

	page.Editor = editing
	if page.Editable && editing == nil {
		page.Editor = editorFor(c.Query("edit"), targets)
	}

	if page.Editable {
		page.Deleting = deletingOf(page.Targets, c.Query("delete"))
	}

	c.Status(status)

	return frame.Render(c, view.Shell, settingsUI.NotificationsPage(page))
}

// history reads a page of the notification history.
//
// Parameters:
//   - c: the request, whose ?before= pages back.
//   - preferences: how the caller reads times.
//
// Returns:
//   - []settingsUI.HistoryRow: the notifications.
//   - string: the link to older ones, or "" on the last page.
//   - error: a failed query.
func (s *Page) history(c fiber.Ctx, preferences *users.Preferences) ([]settingsUI.HistoryRow, string, error) {
	var before time.Time

	if raw := c.Query("before"); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err == nil {
			before = parsed
		}
	}

	records, err := s.deps.Notifications.History(c.Context(), before, historyRows)
	if err != nil {
		return nil, "", fmt.Errorf("notification history: %w", err)
	}

	rows := make([]settingsUI.HistoryRow, 0, len(records))

	for i := range records {
		rows = append(rows, historyRowOf(&records[i], preferences))
	}

	older := ""

	if len(records) == historyRows {
		last := records[len(records)-1].Time.Format(time.RFC3339Nano)

		older = "/settings/notifications?before=" + url.QueryEscape(last)
	}

	return rows, older, nil
}

// savePolicy saves where targets may send. Every service chosen saves as
// every service. A refused form draws the page again.
//
// Parameters:
//   - c: the request, with the private networks switch and the services.
//
// Returns:
//   - error: a failed statement, or a failure to write or redirect.
func (s *Page) savePolicy(c fiber.Ctx) error {
	chosen := c.Request().PostArgs().PeekMulti("services")
	policy := notify.Policy{
		Services: make([]string, 0, len(chosen)), AllowPrivate: c.FormValue("private") == "on", AllowLoopback: false,
	}

	for _, service := range chosen {
		policy.Services = append(policy.Services, string(service))
	}

	slices.Sort(policy.Services)

	switch {
	case len(policy.Services) == 0:
		return s.drawNotifications(c, fiber.StatusBadRequest, "", "Nothing was saved. Choose at least one service.",
			nil)
	case slices.Equal(policy.Services, notify.Services()):
		policy.Services = nil
	default:
	}

	err := s.deps.Notifications.SavePolicy(c.Context(), authz.CallerOf(c).User.Subject, policy)
	if errors.Is(err, notify.ErrInvalid) {
		problem := "Nothing was saved. " + sentence(err, notify.ErrInvalid)

		return s.drawNotifications(c, fiber.StatusBadRequest, "", problem, nil)
	}

	if err != nil {
		return fmt.Errorf("save the notification policy: %w", err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/notifications?done=policy")
}

// showNotifications draws the Notifications page. ?done= names a change
// just made.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) showNotifications(c fiber.Ctx) error {
	return s.drawNotifications(c, fiber.StatusOK, notificationNotices[c.Query("done")], "", nil)
}

// testTarget sends a test to a target. The editor sends what was typed. A
// typed URL is tested before it is saved. Without one, the saved URL is
// tested. htmx gets only the result. The editor then keeps what was typed.
// Without htmx, the page is drawn again.
//
// Parameters:
//   - c: the request, whose :id or id field names a saved target.
//
// Returns:
//   - error: a 404 for a target that does not exist, or a failure to write
//     or redirect.
func (s *Page) testTarget(c fiber.Ctx) error {
	id := c.Params("id")
	if id == "" {
		id = c.FormValue("id")
	}

	// A test needs no severity. A form without one still tests.
	draft, _ := draftOf(c)

	shown, err := s.deps.Notifications.Test(c.Context(), authz.CallerOf(c).User.Subject, id, &draft)
	if errors.Is(err, notify.ErrNotFound) {
		return fiber.ErrNotFound
	}

	status, text := testOutcome(shown, err)

	if c.Get("HX-Request") == "true" {
		c.Status(status)
		c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)

		renderErr := settingsUI.TestResult(err == nil, text).Render(c.Context(), c.Response().BodyWriter())
		if renderErr != nil {
			return fmt.Errorf("write the test result: %w", renderErr)
		}

		return nil
	}

	var editing *settingsUI.Editor

	if c.Request().PostArgs().Has("name") {
		editing = editorOf(id, &draft, id != "")
	}

	if err == nil && editing == nil {
		return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/notifications?done=tested")
	}

	if err == nil {
		return s.drawNotifications(c, status, text, "", editing)
	}

	return s.drawNotifications(c, status, "", text, editing)
}

// updateTarget changes a target from the form.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a target that does not exist, a failed statement, or
//     a failure to write or redirect.
func (s *Page) updateTarget(c fiber.Ctx) error {
	id := c.Params("id")

	draft, problem := draftOf(c)
	if problem == "" {
		_, err := s.deps.Notifications.Update(c.Context(), authz.CallerOf(c).User.Subject, id, &draft)
		if err == nil {
			return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/notifications?done=changed")
		}

		if errors.Is(err, notify.ErrNotFound) {
			return fiber.ErrNotFound
		}

		problem, err = targetProblem(err)
		if err != nil {
			return err
		}
	}

	return s.drawNotifications(c, fiber.StatusBadRequest, "", problem, editorOf(id, &draft, true))
}

// countsOf says how many targets there are and how many are enabled, such
// as "4 targets · 3 enabled".
//
// Parameters:
//   - targets: the targets.
//
// Returns:
//   - string: the counts.
func countsOf(targets []notify.View) string {
	enabled := 0

	for _, target := range targets {
		if target.Enabled && !target.NeedsURL {
			enabled++
		}
	}

	return util.Counted(len(targets), "target") + " · " + strconv.Itoa(enabled) + " enabled"
}

// deliveryOf says what became of a notification at each target.
//
// Parameters:
//   - deliveries: each target's outcome.
//
// Returns:
//   - delivery: the outcomes, such as "phone sent · team failed".
//   - reasons: why each failure failed, or "".
//   - trouble: true when some target did not get it.
//
//nolint:nonamedreturns // Same-type returns need names.
func deliveryOf(deliveries []notify.Delivery) (delivery, reasons string, trouble bool) {
	if len(deliveries) == 0 {
		return "No target receives this severity", "", false
	}

	outcomes := make([]string, 0, len(deliveries))
	failures := make([]string, 0, len(deliveries))

	for _, one := range deliveries {
		outcomes = append(outcomes, one.Target+" "+string(one.Outcome))

		if one.Outcome != notify.OutcomeSent && one.Outcome != notify.OutcomePending {
			trouble = true
		}

		if one.Reason != "" {
			failures = append(failures, one.Target+": "+one.Reason)
		}
	}

	return strings.Join(outcomes, " · "), strings.Join(failures, ". "), trouble
}

// deletingOf finds the target a delete asks to confirm.
//
// Parameters:
//   - rows: the targets.
//   - id: the ?delete= value.
//
// Returns:
//   - *settingsUI.TargetRow: the target, or nil.
func deletingOf(rows []settingsUI.TargetRow, id string) *settingsUI.TargetRow {
	index := slices.IndexFunc(rows, func(row settingsUI.TargetRow) bool { return row.ID == id })
	if id == "" || index < 0 {
		return nil
	}

	return &rows[index]
}

// draftOf reads a target from the form. The URL becomes a secret at once.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - notify.Draft: the target.
//   - string: a problem with the form, or "".
func draftOf(c fiber.Ctx) (notify.Draft, string) {
	severity, err := notify.ParseSeverity(c.FormValue("minSeverity"))
	draft := notify.Draft{
		URL: secret.Secret(strings.TrimSpace(c.FormValue("url"))), Name: c.FormValue("name"), MinSeverity: severity,
		Enabled: c.FormValue("enabled") == "on",
	}

	if err != nil {
		return draft, "Choose a minimum severity."
	}

	return draft, ""
}

// editorFor opens the editor the query asks for. That is a target by its ID or
// "new". Without either, the editor adds a target.
//
// Parameters:
//   - edit: the ?edit= value.
//   - targets: the targets.
//
// Returns:
//   - *settingsUI.Editor: the editor.
func editorFor(edit string, targets []notify.View) *settingsUI.Editor {
	for _, target := range targets {
		if target.ID == edit {
			return &settingsUI.Editor{
				ID: target.ID, Name: target.Name, Minimum: target.MinSeverity.String(), HasURL: !target.NeedsURL,
				Enabled: target.Enabled,
			}
		}
	}

	return &settingsUI.Editor{ID: "", Name: "", Minimum: notify.SeverityWarning.String(), HasURL: false, Enabled: true}
}

// editorOf keeps what an admin entered after a change failed. The URL is
// never sent back to the page.
//
// Parameters:
//   - id: the target, or "" for a new one.
//   - draft: what the admin entered.
//   - hasURL: whether the target keeps a URL when the field is empty.
//
// Returns:
//   - *settingsUI.Editor: the editor.
func editorOf(id string, draft *notify.Draft, hasURL bool) *settingsUI.Editor {
	minimum := ""
	if draft.MinSeverity != 0 {
		minimum = draft.MinSeverity.String()
	}

	return &settingsUI.Editor{ID: id, Name: draft.Name, Minimum: minimum, HasURL: hasURL, Enabled: draft.Enabled}
}

// historyRowOf describes one notification for the page.
//
// Parameters:
//   - record: the notification.
//   - preferences: how the caller reads times.
//
// Returns:
//   - settingsUI.HistoryRow: the row.
func historyRowOf(record *notify.Record, preferences *users.Preferences) settingsUI.HistoryRow {
	delivery, reasons, trouble := deliveryOf(record.Deliveries)

	return settingsUI.HistoryRow{
		ID: record.ID, Time: credentials.Stamp(record.Time, preferences), Severity: titled(record.Severity.String()),
		Title: record.Title, Delivery: delivery, Reasons: reasons, Tone: severityTones[record.Severity],
		Trouble: trouble,
	}
}

// rowsOf describes the targets for the page.
//
// Parameters:
//   - targets: the targets.
//
// Returns:
//   - []settingsUI.TargetRow: the rows.
func rowsOf(targets []notify.View) []settingsUI.TargetRow {
	rows := make([]settingsUI.TargetRow, 0, len(targets))

	for _, target := range targets {
		rows = append(rows, settingsUI.TargetRow{
			ID: target.ID, Name: target.Name, Minimum: titled(target.MinSeverity.String()), SendsTo: target.Display,
			MinimumTone: severityTones[target.MinSeverity], Disabled: !target.Enabled,
			NeedsURL: target.NeedsURL,
		})
	}

	return rows
}

// rulesOf builds the Delivery rules card. Without a list of services, every
// service is chosen.
//
// Parameters:
//   - policy: where targets may send.
//
// Returns:
//   - settingsUI.Rules: the card.
func rulesOf(policy notify.Policy) settingsUI.Rules {
	services := notify.Services()
	rules := settingsUI.Rules{Services: make([]settingsUI.Choice, 0, len(services)), AllowPrivate: policy.AllowPrivate}

	for _, service := range services {
		rules.Services = append(rules.Services, settingsUI.Choice{
			Value: service, Label: service,
			Chosen: len(policy.Services) == 0 || slices.Contains(policy.Services, service),
		})
	}

	return rules
}

// targetProblem turns a refused change into a sentence for the page.
//
// Parameters:
//   - err: the failure.
//
// Returns:
//   - string: the sentence, for a refusal.
//   - error: err, when it is no refusal.
func targetProblem(err error) (string, error) {
	switch {
	case errors.Is(err, notify.ErrInvalid):
		return sentence(err, notify.ErrInvalid), nil
	case errors.Is(err, notify.ErrReadOnly):
		return "Targets can't change without gpsu's seal key.", nil
	default:
		return "", fmt.Errorf("notification target: %w", err)
	}
}

// testOutcome says what became of a test.
//
// Parameters:
//   - shown: where the test went without credentials.
//   - err: why it failed, or nil.
//
// Returns:
//   - int: the response's status code.
//   - string: the sentence for the page.
func testOutcome(shown string, err error) (int, string) {
	switch {
	case err == nil:
		return fiber.StatusOK, "Test notification sent to " + shown + ". Check that it arrived."
	case errors.Is(err, notify.ErrTooSoon):
		return fiber.StatusTooManyRequests, "Wait a few seconds before testing it again."
	case errors.Is(err, notify.ErrInvalid):
		return fiber.StatusBadRequest, sentence(err, notify.ErrInvalid)
	default:
		return fiber.StatusBadGateway, "Test notification failed. The service replied: " + err.Error() + "."
	}
}

// titled capitalizes a word. An example is "warning".
//
// Parameters:
//   - word: the word.
//
// Returns:
//   - string: the word, capitalized.
func titled(word string) string {
	if word == "" {
		return ""
	}

	return strings.ToUpper(word[:1]) + word[1:]
}
