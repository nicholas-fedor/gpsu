// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/accounts"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/owner"
	"github.com/nicholas-fedor/gpsu/internal/signin"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
)

// codeLog keeps the setup code the owner service logs.
type codeLog struct {
	// mu guards code.
	mu sync.Mutex

	// code is the setup code.
	code string
}

// Info keeps a logged setup code.
func (l *codeLog) Info(_ context.Context, _ string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()

	for i := 0; i+1 < len(args); i += 2 {
		if args[i] == "setup_code" {
			l.code, _ = args[i+1].(string)
		}
	}
}

// Warn discards a message.
func (*codeLog) Warn(context.Context, string, ...any) {}

// newOwnerFixture returns the handlers of a gpsu without an owner. It logged
// a setup code.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fixture: the fixture.
//   - string: the setup code.
func newOwnerFixture(t *testing.T) (*fixture, string) {
	t.Helper()

	log := &codeLog{mu: sync.Mutex{}, code: ""}

	fix := newFixtureLocal(t, siteURL, false, func(database *store.Store) localParts {
		local, err := accounts.New(&accounts.Config{
			Limits: signin.New(signin.Config{Store: database, Log: nil, Now: nil}), Store: database, Owners: database,
			Factors: nil, Log: nil, Now: nil,
		})
		require.NoError(t, err)

		setup := owner.New(owner.Config{Store: database, Log: log, Now: time.Now})
		require.NoError(t, setup.Start(t.Context()))

		return localParts{local: local, owner: setup, factors: nil}
	})

	return fix, log.code
}

// postOwnerSetup sends the setup form with the page's CSRF token.
//
// Parameters:
//   - t: the test.
//   - form: the form without the token.
//
// Returns:
//   - reply: the response.
//   - string: its body.
func (f *fixture) postOwnerSetup(t *testing.T, form url.Values) (reply, string) {
	t.Helper()

	_, body := f.do(t, http.MethodGet, "/auth/setup", nil, nil)

	match := tokenField.FindStringSubmatch(body)
	require.Len(t, match, 2, "the page carries a CSRF token")

	form.Set(ui.CSRFField, match[1])

	return f.do(t, http.MethodPost, "/auth/setup", http.Header{"Origin": {siteURL}}, form)
}

// TestOwnerSetup covers setting up gpsu's owner. The sign-in page offers it
// while it waits. A wrong code is refused. The right code makes the owner and
// signs them in as an admin. Setup then goes to the sign-in page.
func TestOwnerSetup(t *testing.T) {
	t.Parallel()

	fix, code := newOwnerFixture(t)
	require.NotEmpty(t, code)

	_, body := fix.do(t, http.MethodGet, "/auth/login", nil, nil)
	assert.Contains(t, body, `href="/auth/setup"`)

	page, body := fix.do(t, http.MethodGet, "/auth/setup", nil, nil)
	require.Equal(t, http.StatusOK, page.StatusCode)
	assert.Contains(t, body, "Create the owner account.")
	assert.Equal(t, "no-store", page.Header.Get("Cache-Control"))

	form := url.Values{
		"code": {"WRONG"}, "username": {"nick"}, "password": {newPassword}, "confirm": {newPassword},
	}

	refused, body := fix.postOwnerSetup(t, form)
	require.Equal(t, http.StatusBadRequest, refused.StatusCode)
	assert.Contains(t, body, "That setup code is wrong.")
	assert.Contains(t, body, `value="nick"`, "the username is kept")

	form.Set("code", code)
	form.Set("confirm", newPassword+"!")

	refused, body = fix.postOwnerSetup(t, form)
	require.Equal(t, http.StatusBadRequest, refused.StatusCode)
	assert.Contains(t, body, "The passwords don&#39;t match.")

	form.Set("confirm", newPassword)

	done, _ := fix.postOwnerSetup(t, form)
	require.Equal(t, http.StatusSeeOther, done.StatusCode)
	assert.Equal(t, browser.Home, done.Header.Get("Location"))

	status, caller := fix.me(t, nil)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "local:nick", caller.Subject)
	assert.Equal(t, auth.RoleAdmin, caller.Role)

	after, _ := fix.do(t, http.MethodGet, "/auth/setup", nil, nil)
	assert.Equal(t, http.StatusSeeOther, after.StatusCode)
	assert.Equal(t, "/auth/login", after.Header.Get("Location"))
}
