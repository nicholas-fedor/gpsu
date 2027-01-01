// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"bytes"
	"compress/gzip"
	"errors"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"syscall"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/backup"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/retention"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// backupID names the backup the tests list and restore.
const backupID = "20261021T100000Z-manual"

// errBroken is a failure no page explains.
var errBroken = errors.New("broken")

// listed returns a backup as the service lists it.
//
// Parameters:
//   - kind: why it was made.
//
// Returns:
//   - backup.Backup: the backup.
func listed(kind backup.Kind) backup.Backup {
	return backup.Backup{
		ID: backupID, Size: 2560, Users: 2, Dashboards: 1, Tokens: 0,
		Header: backup.Header{
			Created: time.Date(2026, time.October, 21, 10, 0, 0, 0, time.UTC), Kind: kind, Version: "v0.4.0",
			Format: 1, Schema: 1,
		},
	}
}

// loaded returns a backup of the user sam as the service loads it.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - backup.File: the backup.
func loaded(t *testing.T) backup.File {
	t.Helper()

	var out bytes.Buffer

	zipped := gzip.NewWriter(&out)
	_, err := zipped.Write([]byte(`{"header":{"created":"2026-10-21T10:00:00Z","kind":"manual","format":1},` +
		`"users":[{"subject":"sam","name":"Sam","groupRole":"viewer"}]}`))
	require.NoError(t, err)
	require.NoError(t, zipped.Close())

	file, err := backup.Decode(&out)
	require.NoError(t, err)

	return file
}

// upload builds a request that uploads a backup file.
//
// Parameters:
//   - t: the test.
//   - data: the file, or nil for a form without one.
//
// Returns:
//   - *http.Request: the request.
func upload(t *testing.T, data []byte) *http.Request {
	t.Helper()

	var body bytes.Buffer

	writer := multipart.NewWriter(&body)

	if data != nil {
		part, err := writer.CreateFormFile("file", "gpsu.gpsu")
		require.NoError(t, err)

		_, err = part.Write(data)
		require.NoError(t, err)
	}

	require.NoError(t, writer.Close())

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/settings/backups/upload", &body)
	request.Header.Set(fiber.HeaderContentType, writer.FormDataContentType())

	return request
}

// TestShowBackups covers the Backups page. Each backup is listed with its
// kind, contents, and size. The newest leads the bar. The plan's form shows
// the plan in force. A change just made is confirmed.
func TestShowBackups(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.backups.EXPECT().List().Return([]backup.Backup{listed(backup.KindUploaded)}, nil)

	reply := h.page.Get(t, "/settings/backups?done=created")
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"Backup made.", "Uploaded", `<span class="whitespace-nowrap">2 users</span> ·  <span class="whitespace-nowrap">1 dashboard</span>`, "2 KB", "verified",
		`href="/settings/backups/` + backupID + `/download"`, `name="daily" value="on" checked`,
		`type="time" name="at" value="03:00"`, `<option value="14" selected>14 backups</option>`, "/var/lib/gpsu/backups",
		`action="/settings/backups/history"`, `<option value="336h" selected>14 days</option>`,
		`<option value="9600h" selected>400 days</option>`, `<option value="17520h">2 years</option>`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.NotContains(t, reply.Body, "alertdialog")
}

// TestShowBackupsFails covers a backup directory that cannot be read.
func TestShowBackupsFails(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.backups.EXPECT().List().Return(nil, errBroken)

	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/settings/backups").Status)
}

// TestReviewRestore covers the review of a restore. It says what each
// section would change. A backup that does not exist is a 404. A preview
// that fails is an error.
func TestReviewRestore(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.backups.EXPECT().List().Return([]backup.Backup{listed(backup.KindManual)}, nil)
	h.backups.EXPECT().Load(backupID).Return(loaded(t), nil).Times(2)
	h.backups.EXPECT().Load("missing").Return(backup.File{}, backup.ErrNotFound)
	h.backups.EXPECT().Preview(mock.Anything, "admin", mock.Anything).Return(backup.Preview{
		Settings: []string{"access"}, DashboardsGone: 2, TokensGone: 0, Dashboards: 1, Tokens: 1, OwnerKept: true,
		Users:   backup.UserChanges{Changes: []string{"Sam becomes a viewer"}, Count: 1, LocksOut: false},
		Curves:  &backup.CurveChanges{Changes: []string{"r730xd runs revision 4"}, Revisions: 3, Gone: 1, Fresh: true},
		Servers: &backup.ServerChanges{Changes: []string{"r720 comes back"}, Count: 2, Fresh: false},
	}, nil).Once()
	h.backups.EXPECT().Preview(mock.Anything, "admin", mock.Anything).Return(backup.Preview{}, errBroken).Once()

	reply := h.page.Get(t, "/settings/backups?restore="+backupID)
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"Restoring never changes who owns gpsu.", "The owner's account and API tokens stay as they are.",
		"Restore the backup from", "1 user. Logins are kept.", "Changes access.", "Sam becomes a viewer.",
		"2 dashboards made since go away.", "1 token. Nothing created since then is lost.",
		"3 revisions. 1 revision made since goes away.", "r730xd runs revision 4.", `name="curves" value="on" checked`,
		"2 servers. Fan control restarts for each changed server.", "r720 comes back.", `name="servers" value="on" class`,
		`action="/settings/backups/` + backupID + `/restore"`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/settings/backups?restore="+backupID).Status)
	assert.Equal(t, http.StatusNotFound, h.page.Get(t, "/settings/backups?restore=missing").Status)
}

// TestCreateBackup covers making a backup now. A failure without words of its own
// is an error.
func TestCreateBackup(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.backups.EXPECT().Create(mock.Anything, backup.KindManual).Return(listed(backup.KindManual), nil).Once()
	h.backups.EXPECT().Create(mock.Anything, backup.KindManual).Return(backup.Backup{}, errBroken).Once()

	reply := h.page.Post(t, "/settings/backups", url.Values{})
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/backups?done=created", reply.Header.Get("Location"))

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/backups", url.Values{}).Status)
}

// TestDownloadBackup covers downloading a backup as an attachment. A backup
// that does not exist is not found. One that cannot be read is an error.
func TestDownloadBackup(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.backups.EXPECT().Download(mock.Anything, "admin", backupID).Return([]byte("gz"), nil)
	h.backups.EXPECT().Download(mock.Anything, "admin", "missing").Return(nil, backup.ErrNotFound)
	h.backups.EXPECT().Download(mock.Anything, "admin", "broken").Return(nil, errBroken)

	reply := h.page.Get(t, "/settings/backups/"+backupID+"/download")
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Equal(t, "gz", reply.Body)
	assert.Equal(t, "application/gzip", reply.Header.Get(fiber.HeaderContentType))
	assert.Contains(t, reply.Header.Get(fiber.HeaderContentDisposition), `attachment; filename="gpsu-`+backupID+`.gpsu"`)

	assert.Equal(t, http.StatusNotFound, h.page.Get(t, "/settings/backups/missing/download").Status)
	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/settings/backups/broken/download").Status)
}

// TestUploadBackup covers an upload kept and sent to its review. A form
// without a file and a file that is not a backup are explained. A failure to keep
// it without words of its own is an error.
func TestUploadBackup(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.backups.EXPECT().List().Return(nil, nil)
	h.backups.EXPECT().Import(mock.Anything, mock.Anything).Return(listed(backup.KindUploaded), nil).Once()
	h.backups.EXPECT().Import(mock.Anything, mock.Anything).Return(backup.Backup{}, backup.ErrUnreadable).Once()
	h.backups.EXPECT().Import(mock.Anything, mock.Anything).Return(backup.Backup{}, errBroken).Once()

	reply := h.page.Send(t, upload(t, []byte("gz")))
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/backups?restore="+backupID, reply.Header.Get("Location"))

	reply = h.page.Send(t, upload(t, []byte("text")))
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "This file isn&#39;t a gpsu backup, or a newer version made it.")

	assert.Equal(t, http.StatusInternalServerError, h.page.Send(t, upload(t, []byte("gz"))).Status)

	reply = h.page.Send(t, upload(t, nil))
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Choose a backup file to upload.")
}

// TestRestoreBackup covers restoring the chosen sections. The API tokens stay
// out unless chosen. Each restored user's live streams end. That way they come
// back with what was restored.
func TestRestoreBackup(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.backups.EXPECT().Load(backupID).Return(loaded(t), nil)
	h.backups.EXPECT().Restore(mock.Anything, "admin", mock.Anything, store.Sections{
		Users: true, Settings: true, Dashboards: false, Tokens: false, Curves: true, Servers: true,
	}).Return(listed(backup.KindBeforeRestore), nil)

	stream, stop, ok := h.page.Hub.Subscribe("sam")
	require.True(t, ok)
	t.Cleanup(stop)

	reply := h.page.Post(t, "/settings/backups/"+backupID+"/restore", url.Values{
		"users": {"on"}, "settings": {"on"}, "curves": {"on"}, "servers": {"on"},
	})
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/backups?done=restored", reply.Header.Get("Location"))

	// The stream started with the latest sample. It ends after that.
	for range stream {
	}

	_, open := <-stream
	assert.False(t, open, "the restored user's stream ends")
}

// TestRestoreBackupRefused covers restores that do not happen. A backup that
// does not exist is a 404. One that cannot be read is explained. So is a
// restore that would leave no admin or an owner who may not own gpsu. So is a
// backup from a newer gpsu. Any other failure is an error.
func TestRestoreBackupRefused(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.backups.EXPECT().List().Return(nil, nil)
	h.backups.EXPECT().Load("missing").Return(backup.File{}, backup.ErrNotFound)
	h.backups.EXPECT().Load("garbled").Return(backup.File{}, backup.ErrUnreadable)
	h.backups.EXPECT().Load(backupID).Return(loaded(t), nil)

	for _, refusal := range []error{store.ErrLastAdmin, store.ErrOwner, backup.ErrNewerSchema, errBroken} {
		h.backups.EXPECT().Restore(mock.Anything, "admin", mock.Anything, mock.Anything).
			Return(backup.Backup{}, refusal).Once()
	}

	restore := func(id string) int {
		return h.page.Post(t, "/settings/backups/"+id+"/restore", url.Values{"users": {"on"}}).Status
	}

	assert.Equal(t, http.StatusNotFound, restore("missing"))
	assert.Equal(t, http.StatusBadRequest, restore("garbled"))
	assert.Equal(t, http.StatusConflict, restore(backupID))
	assert.Equal(t, http.StatusConflict, restore(backupID))
	assert.Equal(t, http.StatusBadRequest, restore(backupID))
	assert.Equal(t, http.StatusInternalServerError, restore(backupID))
}

// TestRestoreBackupBadEntry covers a backup with an entry that clashes with
// another. The page says that nothing was restored and names the entry.
func TestRestoreBackupBadEntry(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.backups.EXPECT().List().Return(nil, nil)
	h.backups.EXPECT().Load(backupID).Return(loaded(t), nil)
	h.backups.EXPECT().Restore(mock.Anything, "admin", mock.Anything, mock.Anything).
		Return(backup.Backup{}, refusal.Wrap(store.ErrBadEntry, "the backup's theme Night clashes with another theme", errBroken))

	reply := h.page.Post(t, "/settings/backups/"+backupID+"/restore", url.Values{"settings": {"on"}})
	assert.Equal(t, http.StatusConflict, reply.Status)
	assert.Contains(t, html.UnescapeString(reply.Body), "Not restored. The backup's theme Night clashes with another theme. "+
		"Correct the file and upload it again, or restore another backup.")
	assert.NotContains(t, reply.Body, errBroken.Error())
}

// TestBackupNotWritten covers a backup that can't be written into a directory that
// can't be listed either. A new backup, an upload, and a restore each say what
// didn't happen and why.
func TestBackupNotWritten(t *testing.T) {
	t.Parallel()

	const why = "gpsu isn't allowed to write to the backup directory."

	h := newFixture(t, auth.RoleAdmin)
	unwritten := refusal.Wrap(backup.ErrNotWritten, why, syscall.EACCES)

	h.backups.EXPECT().List().Return(nil, errBroken).Maybe()
	h.backups.EXPECT().Load(backupID).Return(loaded(t), nil)
	h.backups.EXPECT().Create(mock.Anything, backup.KindManual).Return(backup.Backup{}, unwritten)
	h.backups.EXPECT().Import(mock.Anything, mock.Anything).Return(backup.Backup{}, unwritten)
	h.backups.EXPECT().Restore(mock.Anything, "admin", mock.Anything, mock.Anything).
		Return(backup.Backup{}, unwritten)

	for want, reply := range map[string]pagetest.Reply{
		"No backup was made. " + why:         h.page.Post(t, "/settings/backups", url.Values{}),
		"The backup wasn't uploaded. " + why: h.page.Send(t, upload(t, []byte("gz"))),
		"The backup wasn't restored. gpsu couldn't back up the current state first. " + why: h.page.Post(t,
			"/settings/backups/"+backupID+"/restore", url.Values{"users": {"on"}}),
	} {
		assert.Equal(t, http.StatusInternalServerError, reply.Status)
		assert.Equal(t, want, reply.Body)
	}
}

// TestNotWritten covers the page a browser shows for a backup that couldn't be
// written.
func TestNotWritten(t *testing.T) {
	t.Parallel()

	assert.Equal(t, layout.NoticePage{
		Title: "No backup was made", Message: "The disk is full.", Link: "/settings/backups", LinkLabel: "Go to Backups",
	}, browser.PageOf(http.StatusInternalServerError, notWritten("No backup was made", "The disk is full.")))
}

// TestSizeOf covers sizes in bytes, kilobytes, and megabytes.
func TestSizeOf(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "512 B", sizeOf(512))
	assert.Equal(t, "2 KB", sizeOf(2560))
	assert.Equal(t, "2.5 MB", sizeOf(5*mebibyte/2))
}

// TestPlanOf covers the Automatic backups card. It shows the time of day in
// its zone. It offers every number of backups an admin may keep.
func TestPlanOf(t *testing.T) {
	t.Parallel()

	plan := backup.Plan{At: util.TimeOfDay{Hour: 22, Minute: 5}, Keep: 7, Daily: false}
	card := planOf(&plan, time.Date(2026, time.October, 21, 3, 0, 0, 0, time.FixedZone("EDT", -4*60*60)))

	assert.Equal(t, "22:05", card.At)
	assert.Equal(t, "EDT", card.Zone)
	assert.False(t, card.Daily)
	assert.Equal(t, "7", card.Keep.Value)
	assert.Len(t, card.Keep.Options, len(backup.KeepChoices()))
	assert.Equal(t, settingsUI.Option{Value: "3", Label: "3 backups"}, card.Keep.Options[0])
}

// TestSaveHistory covers saving how long the history stays. A saved
// retention is confirmed with its consequence. A retention the service
// refuses and text that does not read draw the page again. A failed
// statement is an error.
func TestSaveHistory(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.backups.EXPECT().List().Return(nil, nil)

	saved := store.Retention{Raw: 3 * day, Rollup: 2 * year}
	h.retention.EXPECT().Save(mock.Anything, "admin", saved).Return(nil).Once()

	reply := h.page.Post(t, "/settings/backups/history", url.Values{"raw": {"72h"}, "rollup": {"17520h"}})
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/backups?done=history", reply.Header.Get("Location"))

	reply = h.page.Get(t, "/settings/backups?done=history")
	assert.Contains(t, reply.Body, "History settings saved. Older history is deleted within the hour.")

	h.retention.EXPECT().Save(mock.Anything, "admin", mock.Anything).
		Return(refusal.Newf(retention.ErrInvalid, "choose how long each reading stays from the list")).Once()

	reply = h.page.Post(t, "/settings/backups/history", url.Values{"raw": {"5h"}, "rollup": {"9600h"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. Choose how long each reading stays from the list.")

	reply = h.page.Post(t, "/settings/backups/history", url.Values{"raw": {"soon"}, "rollup": {"9600h"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. Enter each retention as a duration such as 336h.")

	h.retention.EXPECT().Save(mock.Anything, "admin", mock.Anything).Return(errBroken).Once()

	reply = h.page.Post(t, "/settings/backups/history", url.Values{"raw": {"72h"}, "rollup": {"9600h"}})
	assert.Equal(t, http.StatusInternalServerError, reply.Status)
}

// TestRetentionLabel covers the names of retentions in days and in years.
func TestRetentionLabel(t *testing.T) {
	t.Parallel()

	for length, want := range map[time.Duration]string{
		day: "1 day", 14 * day: "14 days", 400 * day: "400 days", year: "365 days", 2 * year: "2 years",
		5 * year: "5 years",
	} {
		assert.Equal(t, want, retentionLabel(length), "%v", length)
	}
}

// TestSaveBackupPlan covers saving the plan. A saved plan is confirmed. A
// time that does not read and a plan the planner refuses draw the page again
// with what was sent. A failed statement is an error.
func TestSaveBackupPlan(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.backups.EXPECT().List().Return(nil, nil)

	saved := backup.Plan{At: util.TimeOfDay{Hour: 1, Minute: 30}, Keep: 30, Daily: false}
	h.plans.EXPECT().Save(mock.Anything, "admin", saved).Return(nil).Once()

	reply := h.page.Post(t, "/settings/backups/plan", url.Values{"at": {"01:30"}, "keep": {"30"}})
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/backups?done=plan", reply.Header.Get("Location"))

	reply = h.page.Post(t, "/settings/backups/plan", url.Values{"at": {"noon"}, "keep": {"30"}, "daily": {"on"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. Enter a time such as 03:00.")
	assert.Contains(t, reply.Body, `name="daily" value="on" checked`)

	refused := backup.Plan{At: util.TimeOfDay{Hour: 4, Minute: 0}, Keep: 5, Daily: true}
	h.plans.EXPECT().Save(mock.Anything, "admin", refused).
		Return(refusal.Newf(backup.ErrInvalidPlan, "choose how many backups to keep from the list")).Once()

	reply = h.page.Post(t, "/settings/backups/plan", url.Values{"at": {"04:00"}, "keep": {"5"}, "daily": {"on"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. Choose how many backups to keep from the list.")
	assert.Contains(t, reply.Body, `value="04:00"`)

	h.plans.EXPECT().Save(mock.Anything, "admin", mock.Anything).Return(errBroken).Once()

	reply = h.page.Post(t, "/settings/backups/plan", url.Values{"at": {"04:00"}, "keep": {"14"}})
	assert.Equal(t, http.StatusInternalServerError, reply.Status)
}
