// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/backup"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/retention"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/credentials"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// Backups keeps the backups and restores them.
type Backups interface {
	// Create makes a backup of the current state.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - kind: why it is made.
	//
	// Returns:
	//   - backup.Backup: the backup.
	//   - error: [backup.ErrNotWritten], or another failure to make it.
	Create(ctx context.Context, kind backup.Kind) (backup.Backup, error)

	// Dir returns the directory the backups live in.
	//
	// Returns:
	//   - string: the directory.
	Dir() string

	// Download returns a backup's file and records who took it.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - id: the backup.
	//
	// Returns:
	//   - []byte: the file.
	//   - error: [backup.ErrNotFound].
	Download(ctx context.Context, actor, id string) ([]byte, error)

	// Import keeps an uploaded backup beside the others.
	//
	// Parameters:
	//   - ctx: carries values for logging.
	//   - reader: the uploaded file.
	//
	// Returns:
	//   - backup.Backup: the kept backup.
	//   - error: [backup.ErrUnreadable], [backup.ErrNotWritten], or a kept file
	//     that doesn't read back.
	Import(ctx context.Context, reader io.Reader) (backup.Backup, error)

	// List returns the backups with the newest first.
	//
	// Returns:
	//   - []backup.Backup: the backups.
	//   - error: a directory that cannot be read.
	List() ([]backup.Backup, error)

	// Load reads a backup.
	//
	// Parameters:
	//   - id: the backup.
	//
	// Returns:
	//   - backup.File: the backup.
	//   - error: [backup.ErrNotFound], or [backup.ErrUnreadable].
	Load(id string) (backup.File, error)

	// Preview compares a backup with the current state.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin who would restore.
	//   - file: the backup.
	//
	// Returns:
	//   - backup.Preview: what a restore would change.
	//   - error: a failed query.
	Preview(ctx context.Context, actor string, file *backup.File) (backup.Preview, error)

	// Restore applies sections of a backup.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - file: the backup.
	//   - sections: what to restore.
	//
	// Returns:
	//   - backup.Backup: the backup of the state replaced.
	//   - error: [backup.ErrNewerSchema], [store.ErrLastAdmin],
	//     [store.ErrOwner], [backup.ErrNotWritten], or another failure to back
	//     up or restore.
	Restore(ctx context.Context, actor string, file *backup.File, sections store.Sections) (backup.Backup, error)
}

// Plans keeps when the daily backup runs and how many backups stay.
// [backup.Planner] implements it.
type Plans interface {
	// Plan returns the plan in force.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - backup.Plan: the plan.
	//   - error: a failed query.
	Plan(ctx context.Context) (backup.Plan, error)

	// Save replaces the plan.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - plan: the plan.
	//
	// Returns:
	//   - error: [backup.ErrInvalidPlan], or a failed statement.
	Save(ctx context.Context, actor string, plan backup.Plan) error
}

// Retention is how long the history stays. [retention.Service] implements
// it.
type Retention interface {
	// Retention returns the retention in force.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - [store.Retention]: the retention.
	//   - error: a failed query.
	Retention(ctx context.Context) (store.Retention, error)

	// Save replaces the retention.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - kept: the retention.
	//
	// Returns:
	//   - error: [retention.ErrInvalid], or a failed statement.
	Save(ctx context.Context, actor string, kept store.Retention) error
}

// Lengths of time the history may stay.
const (
	// day is a day.
	day = 24 * time.Hour

	// year is 365 days.
	year = 365 * day
)

// Sizes.
const (
	// kibibyte is 1024 bytes.
	kibibyte = 1024

	// mebibyte is 1024 kibibytes.
	mebibyte = 1024 * kibibyte
)

// backupNotices confirm each change after the page is drawn again.
var backupNotices = map[string]string{
	"created":  "Backup made.",
	"plan":     "Backup settings saved.",
	"history":  "History settings saved. Older history is deleted within the hour.",
	"restored": "Backup restored. gpsu backed up the previous state first.",
}

// kindNames name each kind of backup and its badge's tone.
var kindNames = map[backup.Kind]struct {
	// name names it.
	name string

	// tone is how its badge reads.
	tone ui.Tone
}{
	backup.KindScheduled:     {"Scheduled", ui.ToneNormal},
	backup.KindManual:        {"Manual", ui.ToneNormal},
	backup.KindBeforeRestore: {"Before restore", ui.ToneInfo},
	backup.KindUploaded:      {"Uploaded", ui.ToneWarn},
	backup.KindBeforeUpgrade: {"Before upgrade", ui.ToneInfo},
}

// createBackup makes a backup now.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a [browser.Error] for a backup that can't be written, another
//     failure to make it, or a failure to redirect.
func (s *Page) createBackup(c fiber.Ctx) error {
	_, err := s.deps.Backups.Create(c.Context(), backup.KindManual)
	if errors.Is(err, backup.ErrNotWritten) {
		return notWritten("No backup was made", refusal.Sentence(err))
	}

	if err != nil {
		return fmt.Errorf("create backup: %w", err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/backups?done=created")
}

// downloadBackup sends a backup's file.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for an ID that names no backup, or a failure to read it.
func (s *Page) downloadBackup(c fiber.Ctx) error {
	id := c.Params("id")

	data, err := s.deps.Backups.Download(c.Context(), authz.CallerOf(c).User.Subject, id)
	if errors.Is(err, backup.ErrNotFound) {
		return fiber.ErrNotFound
	}

	if err != nil {
		return fmt.Errorf("download backup: %w", err)
	}

	c.Attachment("gpsu-" + id + ".gpsu")
	c.Set(fiber.HeaderContentType, "application/gzip")

	return c.Send(data)
}

// drawBackups writes the Backups page. ?restore= reviews restoring a backup.
//
// Parameters:
//   - c: the request.
//   - status: the response's status code.
//   - notice: confirms a change, or is "".
//   - problem: explains a change that failed, or is "".
//   - typed: the plan a refused form sent, or nil to show the plan in force.
//
// Returns:
//   - error: a 404 for a backup to review that does not exist, a failed
//     query, or a failure to write.
func (s *Page) drawBackups(c fiber.Ctx, status int, notice, problem string, typed *backup.Plan) error {
	view, err := s.deps.Frame.Page(c, "Settings", "settings")
	if err != nil {
		return err
	}

	backups, err := s.deps.Backups.List()
	if err != nil {
		return fmt.Errorf("list backups: %w", err)
	}

	if typed == nil {
		plan, readErr := s.deps.Plans.Plan(c.Context())
		if readErr != nil {
			return fmt.Errorf("read the backup plan: %w", readErr)
		}

		typed = &plan
	}

	kept, err := s.deps.Retention.Retention(c.Context())
	if err != nil {
		return fmt.Errorf("read the history retention: %w", err)
	}

	page := settingsUI.Backups{
		Review: nil, Last: "", Notice: notice, Error: problem, CSRFToken: view.Shell.CSRFToken,
		Tabs: tabsOf("backups"), Dir: s.deps.Backups.Dir(), Rows: make([]settingsUI.BackupRow, 0, len(backups)),
		Plan: planOf(typed, time.Now()), History: historyOf(kept),
	}

	for i := range backups {
		made := &backups[i]
		kind := kindNames[made.Header.Kind]

		page.Rows = append(page.Rows, settingsUI.BackupRow{
			ID: made.ID, Time: credentials.Stamp(made.Header.Created, &view.Preferences), Kind: kind.name,
			Contents: contentsOf(made), Size: sizeOf(made.Size), Tone: kind.tone,
		})
	}

	if len(backups) > 0 {
		page.Last = "Last backup " + page.Rows[0].Time + " · " + page.Rows[0].Size + " · verified"
	}

	if id := c.Query("restore"); id != "" {
		page.Review, err = s.review(c, id)
		if err != nil {
			return err
		}
	}

	c.Status(status)

	return frame.Render(c, view.Shell, settingsUI.BackupsPage(page))
}

// restoreBackup restores the chosen sections of a backup. Every user's live
// streams end. That way each comes back with what is restored.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a backup that does not exist, a [browser.Error] when the
//     current state can't be backed up first, a failed restore, or a failure to
//     write.
func (s *Page) restoreBackup(c fiber.Ctx) error {
	file, err := s.deps.Backups.Load(c.Params("id"))
	if errors.Is(err, backup.ErrNotFound) {
		return fiber.ErrNotFound
	}

	if err != nil {
		return s.drawBackups(c, fiber.StatusBadRequest, "", "That backup cannot be read.", nil)
	}

	sections := store.Sections{
		Users: c.FormValue("users") == "on", Settings: c.FormValue("settings") == "on",
		Dashboards: c.FormValue("dashboards") == "on", Tokens: c.FormValue("tokens") == "on",
		Curves: c.FormValue("curves") == "on", Servers: c.FormValue("servers") == "on",
	}

	_, err = s.deps.Backups.Restore(c.Context(), authz.CallerOf(c).User.Subject, &file, sections)
	if err != nil {
		return s.restoreFailed(c, err)
	}

	snapshot := file.Snapshot()
	for _, user := range snapshot.Users {
		s.deps.Live.Disconnect(user.Subject)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/backups?done=restored")
}

// restoreFailed answers a restore that didn't happen. The page says why when the
// admin can act on it.
//
// Parameters:
//   - c: the request.
//   - err: why the restore failed.
//
// Returns:
//   - error: a [browser.Error] when the current state couldn't be backed up
//     first, any failure without a reason for the admin, or a failure to write.
func (s *Page) restoreFailed(c fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, store.ErrLastAdmin):
		return s.drawBackups(c, fiber.StatusConflict, "",
			"Not restored. The backup has no enabled admin. Restoring it would lock everyone out.", nil)
	case errors.Is(err, store.ErrOwner):
		return s.drawBackups(c, fiber.StatusConflict, "",
			"Not restored. You own gpsu, but in this backup you aren't an enabled admin with a local password.", nil)
	case errors.Is(err, store.ErrBadEntry):
		return s.drawBackups(c, fiber.StatusConflict, "", "Not restored. "+refusal.Sentence(err)+
			" Correct the file and upload it again, or restore another backup.", nil)
	case errors.Is(err, backup.ErrNewerSchema):
		return s.drawBackups(c, fiber.StatusBadRequest, "",
			"Not restored. A newer version of gpsu made this backup. Upgrade gpsu first.", nil)
	case errors.Is(err, backup.ErrNotWritten):
		return notWritten("The backup wasn't restored",
			"gpsu couldn't back up the current state first. "+refusal.Sentence(err))
	default:
		return fmt.Errorf("restore backup: %w", err)
	}
}

// review builds the confirmation of a restore.
//
// Parameters:
//   - c: the request.
//   - id: the backup.
//
// Returns:
//   - *settingsUI.Review: the confirmation.
//   - error: a 404 for a backup that does not exist, or a failed query.
func (s *Page) review(c fiber.Ctx, id string) (*settingsUI.Review, error) {
	file, err := s.deps.Backups.Load(id)
	if err != nil {
		return nil, fiber.ErrNotFound
	}

	caller := authz.CallerOf(c)

	preview, err := s.deps.Backups.Preview(c.Context(), caller.User.Subject, &file)
	if err != nil {
		return nil, fmt.Errorf("preview restore: %w", err)
	}

	preferences, err := s.deps.Frame.Preferences(c.Context(), caller.User.Subject)
	if err != nil {
		return nil, err
	}

	settings := "No differences."
	if len(preview.Settings) > 0 {
		settings = "Changes " + strings.Join(preview.Settings, ", ") + "."
	}

	review := &settingsUI.Review{
		ID: id, Question: "Restore the backup from " + credentials.Stamp(file.Header().Created, &preferences) + "?",
		Users: util.Counted(preview.Users.Count, "user") + ". Logins are kept.", Settings: settings,
		Dashboards: util.Counted(preview.Dashboards, "dashboard") + ". " + gone(preview.DashboardsGone, "dashboard",
			"goes away", "go away"),
		Tokens: util.Counted(preview.Tokens, "token") + ". " + gone(preview.TokensGone, "token",
			"stops working", "stop working"),
		Curves: "", Servers: "", Changes: preview.Users.Changes, CurveChanges: nil, ServerChanges: nil,
		OwnerKept: preview.OwnerKept, LocksOut: preview.Users.LocksOut, CurvesChosen: false, ServersChosen: false,
	}

	if curves := preview.Curves; curves != nil {
		review.Curves = util.Counted(curves.Revisions, "revision") + ". " + gone(curves.Gone, "revision",
			"goes away", "go away")
		review.CurveChanges, review.CurvesChosen = curves.Changes, curves.Fresh
	}

	if servers := preview.Servers; servers != nil {
		review.Servers = util.Counted(servers.Count, "server") + ". Fan control restarts for each changed server."
		review.ServerChanges, review.ServersChosen = servers.Changes, servers.Fresh
	}

	return review, nil
}

// showBackups draws the Backups page. ?done= names a change just made.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) showBackups(c fiber.Ctx) error {
	return s.drawBackups(c, fiber.StatusOK, backupNotices[c.Query("done")], "", nil)
}

// saveBackupPlan saves when the daily backup runs and how many backups stay.
// A refused form draws the page again with what was sent.
//
// Parameters:
//   - c: the request, with the switch, the time of day, and the number kept.
//
// Returns:
//   - error: a failed statement, or a failure to write or redirect.
func (s *Page) saveBackupPlan(c fiber.Ctx) error {
	plan := backup.Plan{At: util.TimeOfDay{Hour: 0, Minute: 0}, Keep: 0, Daily: c.FormValue("daily") == "on"}

	// A number that does not read stays 0. The planner refuses it.
	keep, err := strconv.Atoi(c.FormValue("keep"))
	if err == nil {
		plan.Keep = keep
	}

	at, err := util.ParseTimeOfDay(c.FormValue("at"))
	if err != nil {
		return s.drawBackups(c, fiber.StatusBadRequest, "", "Nothing was saved. Enter a time such as 03:00.", &plan)
	}

	plan.At = at

	err = s.deps.Plans.Save(c.Context(), authz.CallerOf(c).User.Subject, plan)
	if errors.Is(err, backup.ErrInvalidPlan) {
		return s.drawBackups(c, fiber.StatusBadRequest, "",
			"Nothing was saved. "+refusal.Sentence(err), &plan)
	}

	if err != nil {
		return fmt.Errorf("save the backup plan: %w", err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/backups?done=plan")
}

// saveHistory saves how long the history stays. A refused form draws the
// page again.
//
// Parameters:
//   - c: the request, with how long each reading and each summary stays.
//
// Returns:
//   - error: a failed statement, or a failure to write or redirect.
func (s *Page) saveHistory(c fiber.Ctx) error {
	text := retention.Text{Raw: c.FormValue("raw"), Rollup: c.FormValue("rollup")}

	kept, err := text.Retention()
	if err == nil {
		err = s.deps.Retention.Save(c.Context(), authz.CallerOf(c).User.Subject, kept)
	}

	if errors.Is(err, retention.ErrInvalid) {
		return s.drawBackups(c, fiber.StatusBadRequest, "", "Nothing was saved. "+refusal.Sentence(err),
			nil)
	}

	if err != nil {
		return fmt.Errorf("save the history retention: %w", err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/backups?done=history")
}

// uploadBackup keeps an uploaded backup and reviews restoring it.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a [browser.Error] for a backup that can't be written, another
//     failure to keep it, or a failure to write or redirect.
func (s *Page) uploadBackup(c fiber.Ctx) error {
	header, err := c.FormFile("file")
	if err != nil {
		return s.drawBackups(c, fiber.StatusBadRequest, "", "Choose a backup file to upload.", nil)
	}

	upload, err := header.Open()
	if err != nil {
		return fmt.Errorf("open upload: %w", err)
	}

	defer upload.Close()

	kept, err := s.deps.Backups.Import(c.Context(), upload)
	if errors.Is(err, backup.ErrUnreadable) {
		return s.drawBackups(c, fiber.StatusBadRequest, "",
			"This file isn't a gpsu backup, or a newer version made it.", nil)
	}

	if errors.Is(err, backup.ErrNotWritten) {
		return notWritten("The backup wasn't uploaded", refusal.Sentence(err))
	}

	if err != nil {
		return fmt.Errorf("keep upload: %w", err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/backups?restore=" + kept.ID)
}

// contentsOf counts what a backup holds.
//
// Parameters:
//   - made: the backup.
//
// Returns:
//   - string: the counts, such as "6 users · 2 dashboards".
func contentsOf(made *backup.Backup) string {
	return util.Counted(made.Users, "user") + " · " + util.Counted(made.Dashboards, "dashboard")
}

// gone says how many things made since a restore would remove. It says so when
// none would.
//
// Parameters:
//   - count: how many.
//   - thing: what, in the singular.
//   - one: what happens to one, such as "goes away".
//   - many: what happens to several, such as "go away".
//
// Returns:
//   - string: the sentence.
func gone(count int, thing, one, many string) string {
	switch count {
	case 0:
		return "Nothing created since then is lost."
	case 1:
		return "1 " + thing + " made since " + one + "."
	default:
		return util.Counted(count, thing) + " made since " + many + "."
	}
}

// notWritten refuses a request whose backup couldn't be written. It answers with
// a page of its own. The Backups page lists the directory, and what stopped the
// write can stop that too.
//
// Parameters:
//   - title: what didn't happen, without a period.
//   - message: why, in sentences.
//
// Returns:
//   - error: the refusal.
func notWritten(title, message string) error {
	return browser.Refuse(fiber.StatusInternalServerError, title+". "+message, layout.NoticePage{
		Title: title, Message: message, Link: "/settings/backups", LinkLabel: "Go to Backups",
	})
}

// planOf builds the Automatic backups card.
//
// Parameters:
//   - plan: the plan to show.
//   - now: the current time. Its zone names the plan's time zone.
//
// Returns:
//   - settingsUI.BackupPlan: the card.
func planOf(plan *backup.Plan, now time.Time) settingsUI.BackupPlan {
	zone, _ := now.Zone()
	choices := backup.KeepChoices()

	keep := settingsUI.Field{
		Name: "keep", Label: "Backups kept", Tip: "", Value: strconv.Itoa(plan.Keep),
		Options: make([]settingsUI.Option, 0, len(choices)),
	}

	for _, choice := range choices {
		keep.Options = append(keep.Options, settingsUI.Option{
			Value: strconv.Itoa(choice), Label: util.Counted(choice, "backup"),
		})
	}

	return settingsUI.BackupPlan{At: plan.At.String(), Zone: zone, Keep: keep, Daily: plan.Daily}
}

// historyOf builds the History card.
//
// Parameters:
//   - kept: the retention in force.
//
// Returns:
//   - settingsUI.History: the card.
func historyOf(kept store.Retention) settingsUI.History {
	choices := retention.Offered()

	return settingsUI.History{
		Raw:    retentionField("raw", "Each reading", choices.Raw, kept.Raw),
		Rollup: retentionField("rollup", "5-minute summaries", choices.Rollup, kept.Rollup),
	}
}

// retentionField builds one retention's choices.
//
// Parameters:
//   - name: the form field.
//   - label: names it.
//   - choices: what it may be.
//   - value: what it is.
//
// Returns:
//   - settingsUI.Field: the field.
func retentionField(name, label string, choices []time.Duration, value time.Duration) settingsUI.Field {
	field := settingsUI.Field{
		Name: name, Label: label, Tip: "", Value: util.FormatDuration(value),
		Options: make([]settingsUI.Option, 0, len(choices)),
	}

	for _, choice := range choices {
		field.Options = append(field.Options, settingsUI.Option{
			Value: util.FormatDuration(choice), Label: retentionLabel(choice),
		})
	}

	return field
}

// retentionLabel names how long history stays, such as "14 days" or
// "2 years".
//
// Parameters:
//   - length: how long it stays.
//
// Returns:
//   - string: the name.
func retentionLabel(length time.Duration) string {
	if length >= 2*year && length%year == 0 {
		return util.Counted(int(length/year), "year")
	}

	return util.Counted(int(length/day), "day")
}

// sizeOf names a file's size. An example is "2.4 MB".
//
// Parameters:
//   - size: the size in bytes.
//
// Returns:
//   - string: the size.
func sizeOf(size int64) string {
	switch {
	case size >= mebibyte:
		return strconv.FormatFloat(float64(size)/mebibyte, 'f', 1, 64) + " MB"
	case size >= kibibyte:
		return strconv.FormatInt(size/kibibyte, 10) + " KB"
	default:
		return strconv.FormatInt(size, 10) + " B"
	}
}
