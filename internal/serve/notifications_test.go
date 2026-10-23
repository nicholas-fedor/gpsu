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
//   - *config.Notifications: settings with the fake as their one target.
func gotifyTitles(t *testing.T) (func() []string, *config.Notifications) {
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

	target := notify.Target{
		URL:  secret.Secret("gotify://" + strings.TrimPrefix(server.URL, "http://") + "/Aabcdefghijklmn?disabletls=yes"),
		Name: "phone", MinSeverity: notify.SeverityInfo,
	}

	return func() []string {
		mu.Lock()
		defer mu.Unlock()

		return append([]string(nil), titles...)
	}, &config.Notifications{
		Targets: []config.Notification{{URLRef: nil, Target: target}},
		Policy:  notify.Policy{Services: nil, AllowPrivate: true, AllowLoopback: true},
	}
}

// TestServeNotifies covers notifications over the daemon's life. gpsu says
// it started and stopped.
func TestServeNotifies(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	titles, notifications := gotifyTitles(t)
	cfg.Notifications = notifications

	ctx, cancel := context.WithCancel(t.Context())
	result := fix.start(ctx, cfg)
	<-fix.address

	require.Eventually(t, func() bool { return len(titles()) == 1 }, 5*time.Second, time.Millisecond)

	cancel()
	require.NoError(t, <-result)
	assert.Equal(t, []string{"gpsu started", "gpsu stopped"}, titles())
}

// TestServeNotifiesHandbackFailure covers a BMC that stops answering before
// gpsu stops. The failed handback is reported before gpsu says it stopped.
func TestServeNotifiesHandbackFailure(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	titles, notifications := gotifyTitles(t)
	cfg.Notifications = notifications

	ctx, cancel := context.WithCancel(t.Context())
	result := fix.start(ctx, cfg)
	<-fix.address

	require.Eventually(t, func() bool { return fix.manual("a") }, 5*time.Second, time.Millisecond)

	fix.sessions["a"].Drop(1 << 20)
	cancel()
	require.NoError(t, <-result)

	assert.Equal(t, []string{"gpsu started", "a's fans were not handed back to the iDRAC", "gpsu stopped"}, titles())
}

// TestStartNotificationsNone covers a daemon without targets. Its recorder
// does nothing.
func TestStartNotificationsNone(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")

	running, err := fix.service.startNotifications(t.Context(), &cfg, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, quiet{}, running.recorder)

	running.recorder.Record("a", nil)
	running.sink.Notify(notify.Event{})
	running.stop(nil, 0)
}

// TestStartNotificationsFails covers a target that cannot be used.
func TestStartNotificationsFails(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	cfg.Notifications = &config.Notifications{
		Targets: []config.Notification{{URLRef: nil, Target: notify.Target{URL: "nosuch://x", Name: "x", MinSeverity: 1}}},
		Policy:  notify.Policy{Services: nil, AllowPrivate: true, AllowLoopback: false},
	}

	_, err := fix.service.startNotifications(t.Context(), &cfg, nil, nil)
	require.ErrorIs(t, err, notify.ErrTarget)
}

// TestLinkTo covers each server's page link. The link needs the API.
func TestLinkTo(t *testing.T) {
	t.Parallel()

	assert.Empty(t, linkTo(&config.Serve{})("a"))

	public, err := url.Parse("https://gpsu.example")
	require.NoError(t, err)

	link := linkTo(&config.Serve{API: &config.API{PublicURL: public}})
	assert.Equal(t, "https://gpsu.example/servers/r730%20xd", link("r730 xd"))
}

// TestStartNotificationsStored covers a target set in the web UI. It is kept
// sealed in the database and sends again after a restart. A configuration
// without targets of its own still runs the manager.
func TestStartNotificationsStored(t *testing.T) {
	t.Parallel()

	fix, cfg := newFixture(t, "a")
	titles, notifications := gotifyTitles(t)
	url := notifications.Targets[0].Target.URL

	notifications.Targets = nil
	cfg.Seal = []config.Secret{{Ref: nil, Value: secret.Secret(strings.Repeat("k", 32))}}
	cfg.Notifications = notifications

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
	first.stop(nil, 0)

	second, err := fix.service.startNotifications(t.Context(), &cfg, keys, database)
	require.NoError(t, err)
	second.started(1)
	second.stop(nil, 0)

	views := second.manager.List()
	require.Len(t, views, 1)
	assert.False(t, views[0].NeedsURL)
	assert.Equal(t, []string{"gpsu stopped", "gpsu started", "gpsu stopped"}, titles(),
		"the first run stops after its target exists, and the second run sends to it")
}
