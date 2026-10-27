// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package account

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/factors"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// laptop is a passkey whose credential ID is "a", "YQ" in its links.
var laptop = factors.Passkey{
	Added: time.Date(2026, time.October, 21, 8, 40, 0, 0, time.UTC), LastUsed: time.Time{}, Name: "Laptop",
	ID: []byte("a"),
}

// TestPasskeysCard covers the Passkeys card. It lists each passkey with its
// links. The rename and remove dialogs name the passkey. A dialog for a
// passkey the caller lacks opens nothing.
func TestPasskeysCard(t *testing.T) {
	t.Parallel()

	h, local, _ := newPasskeyFixture(t, false, []factors.Passkey{laptop})
	local.EXPECT().RequiresSecondFactor(mock.Anything, "operator").Return(false, nil).Maybe()

	body := h.page.Get(t, "/account").Body
	assert.Contains(t, body, "Laptop")
	assert.Contains(t, body, "never used")
	assert.Contains(t, body, `href="/account?dialog=remove-passkey&amp;passkey=YQ"`)

	assert.Contains(t, h.page.Get(t, "/account?dialog=rename-passkey&passkey=YQ").Body, `value="Laptop"`)

	body = h.page.Get(t, "/account?dialog=remove-passkey&passkey=YQ").Body
	assert.Contains(t, body, "Remove Laptop?")
	assert.Contains(t, body, "Your recovery codes stop working too.", "the last factor takes the codes")

	assert.NotContains(t, h.page.Get(t, "/account?dialog=remove-passkey&passkey=Yg").Body, `role="dialog"`)
	assert.NotContains(t, h.page.Get(t, "/account?dialog=rename-passkey").Body, `role="dialog"`)
}

// TestAddPasskey covers adding a passkey. Its start returns the options as
// JSON and keeps the session. Its finish gets that session once. The first
// passkey shows the recovery codes. A later one goes back with a notice. A
// refusal keeps the typed name.
func TestAddPasskey(t *testing.T) {
	t.Parallel()

	h, local, seconds := newPasskeyFixture(t, false, nil)
	seconds.EXPECT().BeginPasskey(mock.Anything, "operator", "operator").Return(factors.Ceremony{
		Options: []byte(`{"challenge":"c"}`), Session: []byte(`{"challenge":"s"}`),
	}, nil).Once()

	reply := h.page.Post(t, "/account/passkeys/begin", url.Values{})
	require.Equal(t, http.StatusOK, reply.Status)
	assert.JSONEq(t, `{"challenge":"c"}`, reply.Body)
	assert.Equal(t, "no-store", reply.Header.Get("Cache-Control"))

	local.EXPECT().AddPasskey(mock.Anything, "operator", secret.Secret("right"), "Laptop",
		[]byte(`{"challenge":"s"}`), []byte(`{"id":"x"}`)).Return([]secret.Secret{"K7QF2-MXR9W"}, nil).Once()

	reply = h.page.Post(t, "/account/passkeys", url.Values{
		"name": {"Laptop"}, "current": {"right"}, "response": {`{"id":"x"}`},
	})
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Contains(t, reply.Body, "<li>K7QF2-MXR9W</li>")

	local.EXPECT().AddPasskey(mock.Anything, "operator", secret.Secret("right"), "Phone", []byte(nil),
		[]byte(`{"id":"y"}`)).Return(nil, nil).Once()

	reply = h.page.Post(t, "/account/passkeys", url.Values{
		"name": {"Phone"}, "current": {"right"}, "response": {`{"id":"y"}`},
	})
	assert.Equal(t, http.StatusSeeOther, reply.Status, "the session was used up")
	assert.Equal(t, "/account?done=passkey-added", reply.Header.Get("Location"))

	local.EXPECT().AddPasskey(mock.Anything, "operator", secret.Secret("wrong"), "Tablet", mock.Anything,
		mock.Anything).Return(nil, accounts.ErrCurrent).Once()

	reply = h.page.Post(t, "/account/passkeys", url.Values{"name": {"Tablet"}, "current": {"wrong"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Current password is incorrect.")
	assert.Contains(t, reply.Body, `name="name" value="Tablet"`)

	seconds.EXPECT().BeginPasskey(mock.Anything, "operator", "operator").
		Return(factors.Ceremony{Options: nil, Session: nil}, factors.ErrNoPasskeys).Once()
	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/account/passkeys/begin", url.Values{}).Status)
}

// TestRenamePasskey covers renaming. A name goes back with a notice. A bad
// name keeps the dialog open with it. A passkey the caller lacks is a 404.
func TestRenamePasskey(t *testing.T) {
	t.Parallel()

	h, _, seconds := newPasskeyFixture(t, false, []factors.Passkey{laptop})
	seconds.EXPECT().RenamePasskey(mock.Anything, "operator", []byte("a"), "Work").Return(nil).Once()
	seconds.EXPECT().RenamePasskey(mock.Anything, "operator", []byte("a"), "").
		Return(factors.ErrPasskeyName).Once()
	seconds.EXPECT().RenamePasskey(mock.Anything, "operator", []byte("b"), "Work").
		Return(store.ErrNotFound).Once()

	reply := h.page.Post(t, "/account/passkeys/YQ/rename", url.Values{"name": {"Work"}})
	assert.Equal(t, "/account?done=passkey-renamed", reply.Header.Get("Location"))

	reply = h.page.Post(t, "/account/passkeys/YQ/rename", url.Values{"name": {""}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Enter a name of 1 to 64 characters.")

	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/account/passkeys/Yg/rename", url.Values{"name": {"Work"}}).Status)
	assert.Equal(t, http.StatusNotFound, h.page.Post(t, "/account/passkeys/!/rename", url.Values{}).Status)
}

// TestRemovePasskey covers removing a passkey after a code. A wrong code
// keeps the dialog open. A right one goes back with a notice.
func TestRemovePasskey(t *testing.T) {
	t.Parallel()

	h, local, _ := newPasskeyFixture(t, true, []factors.Passkey{laptop})
	local.EXPECT().RequiresSecondFactor(mock.Anything, "operator").Return(false, nil).Maybe()
	local.EXPECT().RemovePasskey(mock.Anything, "operator", []byte("a"), "000000").Return(factors.ErrCode).Once()
	local.EXPECT().RemovePasskey(mock.Anything, "operator", []byte("a"), "123456").Return(nil).Once()

	reply := h.page.Post(t, "/account/passkeys/YQ/remove", url.Values{"code": {"000000"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Remove Laptop?")
	assert.NotContains(t, reply.Body, "recovery codes stop working", "the app keeps the codes")

	reply = h.page.Post(t, "/account/passkeys/YQ/remove", url.Values{"code": {"123456"}})
	assert.Equal(t, "/account?done=passkey-removed", reply.Header.Get("Location"))
}
