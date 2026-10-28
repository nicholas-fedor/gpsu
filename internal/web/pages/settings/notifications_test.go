// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/pagetest"
)

// targetViews are an enabled target and a disabled one.
var targetViews = []notify.View{
	{
		Updated: time.Unix(900, 0), ID: "t0", Name: "phone", Display: "gotify://gotify.lan", UpdatedBy: "admin",
		MinSeverity: notify.SeverityWarning, Enabled: false,
	},
	{
		Updated: time.Unix(1000, 0), ID: "t1", Name: "team", Display: "ntfy://ntfy.sh", UpdatedBy: "admin",
		MinSeverity: notify.SeverityCritical, Enabled: true,
	},
}

// sentRecord is a notification one target got and one did not.
var sentRecord = notify.Record{
	Time: time.Date(2026, time.October, 22, 14, 5, 0, 0, time.UTC), ID: "n1", Server: "r730xd",
	Title: "r730xd handed fan control to the iDRAC", Severity: notify.SeverityCritical,
	Deliveries: []notify.Delivery{
		{Target: "phone", Outcome: notify.OutcomeSent, Reason: ""},
		{Target: "team", Outcome: notify.OutcomeFailed, Reason: "server responded with 401"},
	},
}

// expectPage sets up what drawing the page reads.
//
// Parameters:
//   - h: the fixture.
//   - editable: whether a key is configured.
func expectPage(h *fixture, editable bool) {
	h.notifications.EXPECT().List().Return(targetViews).Maybe()
	h.notifications.EXPECT().Editable().Return(editable).Maybe()
	h.notifications.EXPECT().Policy().Return(notify.Policy{
		Services: []string{"gotify", "ntfy"}, AllowPrivate: true, AllowLoopback: false,
	}).Maybe()
	h.notifications.EXPECT().History(mock.Anything, mock.Anything, historyRows).
		Return([]notify.Record{sentRecord}, nil).Maybe()
}

// TestShowNotifications covers the page with a key. It lists the targets,
// the history with what became of each notification, and the events. The
// editor adds a target unless the query opens one. The delivery rules show
// the policy.
func TestShowNotifications(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	expectPage(h, true)

	reply := h.page.Get(t, "/settings/notifications?done=created")
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"Target added.", "gpsu encrypts it with the seal key.",
		"gotify://gotify.lan", "Disabled", "ntfy://ntfy.sh", `href="/settings/notifications?edit=t1"`,
		`href="/settings/notifications?edit=t0"`,
		"r730xd handed fan control to the iDRAC", "phone sent · team failed", "team: server responded with 401",
		"A scheduled backup fails", "Add target", `action="/settings/notifications"`,
		`name="private" value="on" checked`, `name="services" value="gotify" checked`,
		`name="services" value="ntfy" checked`, `name="services" value="slack" class`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.NotContains(t, reply.Body, "alertdialog")

	edit := h.page.Get(t, "/settings/notifications?edit=t1")
	assert.Contains(t, edit.Body, "Edit target · team")
	assert.Contains(t, edit.Body, `action="/settings/notifications/t1"`)
	assert.Contains(t, edit.Body, "A URL is saved. Enter a new one to replace it.")

	deleting := h.page.Get(t, "/settings/notifications?delete=t1")
	assert.Contains(t, deleting.Body, `role="alertdialog"`)
	assert.Contains(t, deleting.Body, `action="/settings/notifications/t1/delete"`)
	assert.NotContains(t, h.page.Get(t, "/settings/notifications?delete=gone").Body, "alertdialog")
}

// TestShowNotificationsReadOnly covers the page without a key. Targets show
// but cannot change. A card names the settings that add the key.
func TestShowNotificationsReadOnly(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	expectPage(h, false)

	reply := h.page.Get(t, "/settings/notifications?edit=t1&delete=t1")
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "Seal key needed")
	assert.NotContains(t, reply.Body, "Add target")
	assert.NotContains(t, reply.Body, "editor-title")
	assert.NotContains(t, reply.Body, "alertdialog")
}

// TestShowNotificationsOff covers a gpsu without notifications. The page
// does not exist.
func TestShowNotificationsOff(t *testing.T) {
	t.Parallel()

	page := pagetest.New(t, auth.RoleAdmin)
	New(Deps{
		Frame: page.Frame, Access: nil, Defaults: nil, Backups: nil, Live: page.Hub, Plans: nil,
		Notifications: nil,
	}).Register(page.Router())

	assert.Equal(t, http.StatusNotFound, page.Get(t, "/settings/notifications").Status)
}

// TestSavePolicy covers saving where targets may send. Every service chosen
// saves as every service. Some services save as those. None chosen is
// refused here. A policy the manager refuses draws the page again. A failed
// statement is an error.
func TestSavePolicy(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	expectPage(h, true)

	all := url.Values{"services": notify.Services(), "private": {"on"}}
	h.notifications.EXPECT().SavePolicy(mock.Anything, "admin",
		notify.Policy{Services: nil, AllowPrivate: true, AllowLoopback: false}).Return(nil).Once()

	reply := h.page.Post(t, "/settings/notifications/policy", all)
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/notifications?done=policy", reply.Header.Get("Location"))
	assert.Contains(t, h.page.Get(t, "/settings/notifications?done=policy").Body, "Delivery rules saved.")

	h.notifications.EXPECT().SavePolicy(mock.Anything, "admin",
		notify.Policy{Services: []string{"gotify", "ntfy"}, AllowPrivate: false, AllowLoopback: false}).
		Return(refusal.Newf(notify.ErrInvalid,
			"change or delete team first, since its service would not be allowed")).Once()

	reply = h.page.Post(t, "/settings/notifications/policy", url.Values{"services": {"ntfy", "gotify"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. Change or delete team first")

	reply = h.page.Post(t, "/settings/notifications/policy", url.Values{"private": {"on"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. Choose at least one service.")

	h.notifications.EXPECT().SavePolicy(mock.Anything, "admin", mock.Anything).Return(errBroken).Once()

	reply = h.page.Post(t, "/settings/notifications/policy", url.Values{"services": {"gotify"}})
	assert.Equal(t, http.StatusInternalServerError, reply.Status)
}

// TestShowNotificationsHistory covers paging back through the history. A
// full page links to older notifications. A history that cannot be read is
// an error.
func TestShowNotificationsHistory(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.notifications.EXPECT().List().Return(nil)
	h.notifications.EXPECT().Editable().Return(false)
	h.notifications.EXPECT().Policy().Return(notify.DefaultPolicy())

	full := make([]notify.Record, historyRows)
	for i := range full {
		full[i] = sentRecord
	}

	before := time.Date(2026, time.October, 21, 0, 0, 0, 0, time.UTC)
	h.notifications.EXPECT().History(mock.Anything, before, historyRows).Return(full, nil).Once()
	h.notifications.EXPECT().History(mock.Anything, time.Time{}, historyRows).Return(nil, errBroken).Once()

	reply := h.page.Get(t, "/settings/notifications?before="+url.QueryEscape(before.Format(time.RFC3339Nano)))
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "?before="+url.QueryEscape(sentRecord.Time.Format(time.RFC3339Nano)))
	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/settings/notifications").Status)
}

// TestCreateTarget covers adding a target. A refusal draws the page again with
// the reason and what was entered. It never shows the URL.
func TestCreateTarget(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	expectPage(h, true)
	h.notifications.EXPECT().Create(mock.Anything, "admin", &notify.Draft{
		URL: "gotify://gotify.lan/Aabcdefghijklmn", Name: "team", MinSeverity: notify.SeverityCritical, Enabled: true,
	}).Return(targetViews[1], nil).Once()
	h.notifications.EXPECT().Create(mock.Anything, "admin", mock.Anything).
		Return(notify.View{}, refusal.Newf(notify.ErrInvalid, "a target named %q exists", "team")).Once()
	h.notifications.EXPECT().Create(mock.Anything, "admin", mock.Anything).Return(notify.View{}, errBroken).Once()

	form := url.Values{
		"name": {"team"}, "url": {" gotify://gotify.lan/Aabcdefghijklmn "}, "minSeverity": {"critical"},
		"enabled": {"on"},
	}

	reply := h.page.Post(t, "/settings/notifications", form)
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/notifications?done=created", reply.Header.Get("Location"))

	reply = h.page.Post(t, "/settings/notifications", form)
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "A target named &#34;team&#34; exists.")
	assert.Contains(t, reply.Body, `value="team"`)
	assert.NotContains(t, reply.Body, "Aabcdefghijklmn")

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/notifications", form).Status)

	form.Set("minSeverity", "loud")
	reply = h.page.Post(t, "/settings/notifications", form)
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Choose a minimum severity.")
}

// TestUpdateTarget covers changing a target. An empty URL keeps the URL. A
// target that does not exist is a 404. Without a key, the change is refused.
func TestUpdateTarget(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	expectPage(h, true)
	h.notifications.EXPECT().Update(mock.Anything, "admin", "t1", &notify.Draft{
		URL: "", Name: "pager", MinSeverity: notify.SeverityInfo, Enabled: false,
	}).Return(targetViews[1], nil).Once()
	h.notifications.EXPECT().Update(mock.Anything, "admin", "gone", mock.Anything).
		Return(notify.View{}, notify.ErrNotFound).Once()
	h.notifications.EXPECT().Update(mock.Anything, "admin", "t1", mock.Anything).
		Return(notify.View{}, notify.ErrReadOnly).Once()

	form := url.Values{"name": {"pager"}, "url": {""}, "minSeverity": {"info"}}

	reply := h.page.Post(t, "/settings/notifications/t1", form)
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/notifications?done=changed", reply.Header.Get("Location"))

	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/settings/notifications/gone", form).Status)

	reply = h.page.Post(t, "/settings/notifications/t1", form)
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Targets can&#39;t change without gpsu&#39;s seal key.")
}

// TestDeleteTarget covers deleting a target, one that does not exist, one
// that cannot change without a key, and a failure.
func TestDeleteTarget(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	expectPage(h, true)
	h.notifications.EXPECT().Delete(mock.Anything, "admin", "t1").Return(nil).Once()
	h.notifications.EXPECT().Delete(mock.Anything, "admin", "gone").Return(notify.ErrNotFound).Once()
	h.notifications.EXPECT().Delete(mock.Anything, "admin", "t0").Return(notify.ErrReadOnly).Once()
	h.notifications.EXPECT().Delete(mock.Anything, "admin", "t2").Return(errBroken).Once()

	reply := h.page.Post(t, "/settings/notifications/t1/delete", url.Values{})
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/notifications?done=deleted", reply.Header.Get("Location"))

	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/settings/notifications/gone/delete", url.Values{}).Status)

	reply = h.page.Post(t, "/settings/notifications/t0/delete", url.Values{})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Targets can&#39;t change without gpsu&#39;s seal key.")

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/notifications/t2/delete", url.Values{}).Status)
}

// TestTestTarget covers testing a saved target from its row and each way it
// fails: no such target, too soon, a URL to enter again, and a target that
// refuses.
func TestTestTarget(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	expectPage(h, true)

	saved := &notify.Draft{URL: "", Name: "", MinSeverity: 0, Enabled: false}
	h.notifications.EXPECT().Test(mock.Anything, "admin", "t1", saved).Return("ntfy://ntfy.sh", nil).Once()
	h.notifications.EXPECT().Test(mock.Anything, "admin", "gone", saved).Return("", notify.ErrNotFound).Once()
	h.notifications.EXPECT().Test(mock.Anything, "admin", "t1", saved).Return("", notify.ErrTooSoon).Once()
	h.notifications.EXPECT().Test(mock.Anything, "admin", "t1", saved).
		Return("", refusal.Newf(notify.ErrInvalid, "enter the URL again, since no key opens it")).Once()
	h.notifications.EXPECT().Test(mock.Anything, "admin", "t1", saved).
		Return("", errors.New("the service replied: server responded with 401")).Once()

	reply := h.page.Post(t, "/settings/notifications/t1/test", url.Values{})
	assert.Equal(t, "/settings/notifications?done=tested", reply.Header.Get("Location"))
	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/settings/notifications/gone/test", url.Values{}).Status)

	for _, want := range []struct {
		status int
		text   string
	}{
		{status: http.StatusTooManyRequests, text: "Wait a few seconds"},
		{status: http.StatusBadRequest, text: "Enter the URL again, since no key opens it."},
		{status: http.StatusBadGateway, text: "Test notification failed. The service replied: server responded with 401."},
	} {
		reply = h.page.Post(t, "/settings/notifications/t1/test", url.Values{})
		assert.Equal(t, want.status, reply.Status)
		assert.Contains(t, reply.Body, want.text)
	}
}

// TestTestTypedTarget covers the editor's Send test. htmx gets only the
// result. A typed URL is tested before it is saved. An existing target
// sends its ID. Without htmx, the page is drawn again with the editor as it
// was typed. The URL is never sent back.
func TestTestTypedTarget(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	expectPage(h, true)

	typed := &notify.Draft{
		URL: "gotify://gotify.lan/Aabcdefghijklmn", Name: "phone", MinSeverity: notify.SeverityWarning, Enabled: true,
	}
	h.notifications.EXPECT().Test(mock.Anything, "admin", "", typed).Return("gotify://gotify.lan", nil).Once()
	h.notifications.EXPECT().Test(mock.Anything, "admin", "t1", mock.Anything).
		Return("", errors.New("the service replied: server responded with 401")).Once()
	h.notifications.EXPECT().Test(mock.Anything, "admin", "", typed).Return("gotify://gotify.lan", nil).Once()

	form := url.Values{
		"name": {"phone"}, "url": {"gotify://gotify.lan/Aabcdefghijklmn"}, "minSeverity": {"warning"},
		"enabled": {"on"},
	}

	send := func(values url.Values) pagetest.Reply {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/settings/notifications/test",
			strings.NewReader(values.Encode()))
		request.Header.Set(fiber.HeaderContentType, fiber.MIMEApplicationForm)
		request.Header.Set("Hx-Request", "true")

		return h.page.Send(t, request)
	}

	reply := send(form)
	assert.Equal(t, http.StatusOK, reply.Status)
	assert.Equal(t, `<p class="text-xs text-ok-text" role="status">`+
		`Test notification sent to gotify://gotify.lan. Check that it arrived.</p>`, reply.Body)

	existing := url.Values{"id": {"t1"}, "name": {"team"}, "url": {""}, "minSeverity": {"critical"}}
	reply = send(existing)
	assert.Equal(t, http.StatusBadGateway, reply.Status)
	assert.Contains(t, reply.Body, `class="text-xs text-critical-text"`)
	assert.Contains(t, reply.Body, "Test notification failed. The service replied: server responded with 401.")

	reply = h.page.Post(t, "/settings/notifications/test", form)
	assert.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "Test notification sent to gotify://gotify.lan.")
	assert.Contains(t, reply.Body, `name="name" value="phone"`, "the editor keeps the name")
	assert.NotContains(t, reply.Body, "Aabcdefghijklmn", "the URL is never sent back")
}
