// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/notify"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// gotifyTitles starts a fake Gotify that keeps the titles posted to it.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - func() []string: the titles so far.
//   - [secret.Secret]: the fake's shoutrrr URL.
func gotifyTitles(t *testing.T) (func() []string, secret.Secret) {
	t.Helper()

	var (
		titles []string
		mu     sync.Mutex
	)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var message struct {
			// Title is the message's title.
			Title string `json:"title"`
		}

		if json.NewDecoder(request.Body).Decode(&message) != nil {
			writer.WriteHeader(http.StatusBadRequest)

			return
		}

		mu.Lock()
		titles = append(titles, message.Title)
		mu.Unlock()

		_, _ = writer.Write([]byte(`{"id":1}`))
	}))
	t.Cleanup(server.Close)

	return func() []string {
		mu.Lock()
		defer mu.Unlock()

		return append([]string(nil), titles...)
	}, secret.Secret("gotify://" + strings.TrimPrefix(server.URL, "http://") + "/Aabcdefghijklmn?disabletls=yes")
}

// addTarget stores a notification target in the fixture's database. gpsu
// sends to it once it starts. The fixture's notifications may then reach
// the loopback address.
//
// Parameters:
//   - t: the test.
//   - fix: the fixture.
//   - cfg: the configuration with its seal key.
//   - address: the target's shoutrrr URL.
func addTarget(t *testing.T, fix *fixture, cfg *config.Serve, address secret.Secret) {
	t.Helper()

	fix.service.loopback = true

	database, err := store.Open(t.Context(), store.DriverSQLite, cfg.Store.Path)
	require.NoError(t, err)

	defer func() { assert.NoError(t, database.Close()) }()

	keys, err := keyringOf(cfg.Seal)
	require.NoError(t, err)

	running, err := fix.service.startNotifications(t.Context(), cfg, keys, database)
	require.NoError(t, err)

	_, err = running.manager.Create(t.Context(), "sam",
		&notify.Draft{URL: address, Name: "phone", MinSeverity: notify.SeverityInfo, Enabled: true})
	require.NoError(t, err)
}

// TestServeNotifies covers notifications over the daemon's life. gpsu says
// it started and stopped.
func TestServeNotifies(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	titles, address := gotifyTitles(t)
	addTarget(t, fix, &cfg, address)

	ctx, cancel := context.WithCancel(t.Context())
	result := fix.start(ctx, cfg)
	<-fix.address
	<-fix.address

	require.Eventually(t, func() bool { return len(titles()) == 1 }, 5*time.Second, time.Millisecond)

	cancel()
	require.NoError(t, <-result)
	assert.Equal(t, []string{"gpsu started", "gpsu stopped"}, titles())
}

// TestServeNotifiesHandoffFailure covers a BMC that stops answering before
// gpsu stops. The failed handoff is reported before gpsu says it stopped.
func TestServeNotifiesHandoffFailure(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	titles, address := gotifyTitles(t)
	addTarget(t, fix, &cfg, address)

	ctx, cancel := context.WithCancel(t.Context())
	result := fix.start(ctx, cfg)
	<-fix.address
	<-fix.address

	// gpsu takes the fans before it sets their speed. The notice about stuck fans
	// can't name a speed when the BMC stops answering between the two.
	require.Eventually(t, func() bool { return fix.sessions["a"].Fans().Speed > 0 }, 5*time.Second, time.Millisecond)

	fix.sessions["a"].Drop(1 << 20)
	cancel()
	require.NoError(t, <-result)

	sent := titles()
	require.Len(t, sent, 3)
	assert.Equal(t, "gpsu started", sent[0])
	assert.Regexp(t, `^a's fans are stuck at \d+%$`, sent[1])
	assert.Equal(t, "gpsu stopped", sent[2])
}

// TestStartNotificationsNone covers a daemon without targets. It still
// watches the servers. Its events reach no one.
func TestStartNotificationsNone(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")

	database, err := store.Open(t.Context(), store.DriverSQLite, cfg.Store.Path)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	running, err := fix.service.startNotifications(t.Context(), &cfg, nil, database)
	require.NoError(t, err)
	assert.Empty(t, running.manager.List())
	assert.False(t, running.manager.Editable(), "targets need the seal key")

	running.watch.BackupFailed(errAccept, time.Now())
	running.stop()
}

// TestStartNotificationsFails covers a database that does not answer.
func TestStartNotificationsFails(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")

	database, err := store.Open(t.Context(), store.DriverSQLite, cfg.Store.Path)
	require.NoError(t, err)
	require.NoError(t, database.Close())

	_, err = fix.service.startNotifications(t.Context(), &cfg, nil, database)
	require.Error(t, err)
}

// TestLinkTo covers each server's page link. The link needs the API.
func TestLinkTo(t *testing.T) {
	t.Parallel()

	assert.Empty(t, linkTo(&config.Serve{})("a"))

	public, err := url.Parse("https://gpsu.example")
	require.NoError(t, err)

	link := linkTo(&config.Serve{API: config.API{PublicURL: public}})
	assert.Equal(t, "https://gpsu.example/servers/r730%20xd", link("r730 xd"))
}

// TestStartNotificationsStored covers a target set in the web UI. It is kept
// sealed in the database and sends again after a restart.
func TestStartNotificationsStored(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	titles, url := gotifyTitles(t)
	fix.service.loopback = true

	database, err := store.Open(t.Context(), store.DriverSQLite, cfg.Store.Path)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, database.Close()) })

	keys, err := keyringOf(cfg.Seal)
	require.NoError(t, err)

	first, err := fix.service.startNotifications(t.Context(), &cfg, keys, database)
	require.NoError(t, err)
	require.True(t, first.manager.Editable())

	_, err = first.manager.Create(t.Context(), "sam",
		&notify.Draft{URL: url, Name: "phone", MinSeverity: notify.SeverityInfo, Enabled: true})
	require.NoError(t, err)
	first.watch.Stopped(nil, time.Now())
	first.stop()

	second, err := fix.service.startNotifications(t.Context(), &cfg, keys, database)
	require.NoError(t, err)
	second.watch.Started(time.Now())
	second.watch.Stopped(nil, time.Now())
	second.stop()

	views := second.manager.List()
	require.Len(t, views, 1)
	assert.False(t, views[0].NeedsURL)
	assert.Equal(t, []string{"gpsu stopped", "gpsu started", "gpsu stopped"}, titles(),
		"the first run stops after its target exists, and the second run sends to it")
}
