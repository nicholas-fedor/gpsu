// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// gotifyToken is a token in Gotify's legacy form.
const gotifyToken = "Aabcdefghijklmn"

// gotifyMessage is a message a fake Gotify received.
type gotifyMessage struct {
	// Extras are the message's extras.
	Extras map[string]any `json:"extras"`

	// Title is the title.
	Title string `json:"title"`

	// Message is the text.
	Message string `json:"message"`

	// Key is the token the request carried in its header.
	Key string `json:"-"`

	// Priority is the priority.
	Priority int `json:"priority"`
}

// fakeGotify records the messages posted to it.
type fakeGotify struct {
	// messages holds the messages from oldest to newest.
	messages []gotifyMessage

	// status is the code that answers every post when it is set.
	status int

	// failing is how many posts fail with 503 Service Unavailable before
	// posts work again.
	failing int

	// mu guards the fields above.
	mu sync.Mutex
}

// ServeHTTP records one message.
//
// Parameters:
//   - writer: the response.
//   - request: the post.
func (f *fakeGotify) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.status != 0 {
		writer.WriteHeader(f.status)

		return
	}

	if f.failing > 0 {
		f.failing--
		writer.WriteHeader(http.StatusServiceUnavailable)

		return
	}

	body, err := io.ReadAll(request.Body)
	if err != nil || request.URL.Path != "/message" {
		writer.WriteHeader(http.StatusBadRequest)

		return
	}

	var message gotifyMessage
	if json.Unmarshal(body, &message) != nil {
		writer.WriteHeader(http.StatusBadRequest)

		return
	}

	message.Key = request.Header.Get("X-Gotify-Key")
	f.messages = append(f.messages, message)

	_, _ = writer.Write([]byte(`{"id":1}`))
}

// received returns the messages so far.
//
// Returns:
//   - []gotifyMessage: the messages.
func (f *fakeGotify) received() []gotifyMessage {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]gotifyMessage(nil), f.messages...)
}

// startGotify starts a fake Gotify that stops when the test ends.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *fakeGotify: the fake.
//   - Target: a target that posts to it with its token in a header.
func startGotify(t *testing.T) (*fakeGotify, Target) {
	t.Helper()

	fake := &fakeGotify{messages: nil, status: 0, mu: sync.Mutex{}}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)

	host := strings.TrimPrefix(server.URL, "http://")

	return fake, Target{
		URL:  secret.Secret("gotify://" + host + "/" + gotifyToken + "?disabletls=yes&useheader=yes"),
		Name: "phone", MinSeverity: SeverityInfo,
	}
}

// testPolicy lets targets reach the loopback address. The fakes run there.
var testPolicy = Policy{Services: nil, AllowPrivate: true, AllowLoopback: true}

// TestSendGotify covers a message to Gotify. Its priority follows the
// severity. Its extras ask for plain text and open the server's page. The
// token travels in a header.
func TestSendGotify(t *testing.T) {
	t.Parallel()

	fake, target := startGotify(t)

	sender, err := newSender(target, testPolicy)
	require.NoError(t, err)

	require.NoError(t, sender.send(t.Context(), &Event{
		Server: "r730xd", Title: "Handed off", Message: "Too hot.", Link: "https://gpsu.example/servers/r730xd",
		Severity: SeverityCritical,
	}))

	messages := fake.received()
	require.Len(t, messages, 1)
	assert.Equal(t, "Handed off", messages[0].Title)
	assert.Equal(t, "Too hot.", messages[0].Message)
	assert.Equal(t, 8, messages[0].Priority)
	assert.Equal(t, gotifyToken, messages[0].Key)
	assert.Equal(t, map[string]any{
		"client::display":      map[string]any{"contentType": "text/plain"},
		"client::notification": map[string]any{"click": map[string]any{"url": "https://gpsu.example/servers/r730xd"}},
	}, messages[0].Extras)
}

// TestSendFails covers a target that answers with an error. The error never
// holds the target's token.
func TestSendFails(t *testing.T) {
	t.Parallel()

	fake, target := startGotify(t)
	fake.status = http.StatusUnauthorized

	sender, err := newSender(target, testPolicy)
	require.NoError(t, err)

	err = sender.send(t.Context(), &Event{Title: "t", Message: "m", Severity: SeverityInfo})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), gotifyToken)
}

// TestValidate covers targets that cannot be used. One URL names no service.
// Others name an unknown service or one the policy refuses. The last has a
// token Gotify would not accept. Each reason says what is wrong in words an
// admin reads. None shows the URL's secret.
func TestValidate(t *testing.T) {
	t.Parallel()

	_, target := startGotify(t)
	require.NoError(t, Validate(target, testPolicy))

	for name, test := range map[string]struct {
		url    string
		policy Policy
		reason string
	}{
		"no service":      {url: "//host/x", policy: testPolicy, reason: "the URL names no service"},
		"unknown service": {url: "nosuch://host/x", policy: testPolicy, reason: "Shoutrrr can't use the URL: "},
		"refused service": {
			url: string(target.URL), policy: Policy{Services: []string{"ntfy"}, AllowPrivate: true},
			reason: "the gotify service isn't allowed. Allow it under Delivery rules",
		},
		"bad token": {url: "gotify://gotify.example/short", policy: testPolicy, reason: "Shoutrrr can't use the URL: "},
		"no parse":  {url: "gotify://[::1", policy: testPolicy, reason: "the URL does not parse"},
	} {
		err := Validate(Target{URL: secret.Secret(test.url), Name: "phone", MinSeverity: SeverityInfo}, test.policy)
		require.ErrorIs(t, err, ErrTarget, name)
		assert.NotContains(t, err.Error(), "short", name)

		reason, ok := refusal.Reason(err)
		require.True(t, ok, name)
		assert.True(t, strings.HasPrefix(reason, test.reason), "%s: %q", name, reason)
		assert.NotContains(t, reason, "short", name)
	}
}

// TestCheckAddress covers which addresses targets may reach. Loopback,
// link-local, multicast, and unspecified addresses are always refused.
// Private addresses need the policy's permission.
func TestCheckAddress(t *testing.T) {
	t.Parallel()

	open := Policy{Services: nil, AllowPrivate: true, AllowLoopback: false}
	closed := Policy{Services: nil, AllowPrivate: false, AllowLoopback: false}

	for _, address := range []string{
		"127.0.0.1:80", "[::1]:80", "169.254.169.254:80", "[fe80::1]:80", "224.0.0.1:80", "0.0.0.0:80",
		"[::ffff:127.0.0.1]:80", "not-an-address", "host:80",
	} {
		require.ErrorIs(t, checkAddress(address, open), ErrRefusedAddress, address)
	}

	require.NoError(t, checkAddress("192.168.1.10:443", open))
	require.ErrorIs(t, checkAddress("192.168.1.10:443", closed), ErrRefusedAddress)
	require.NoError(t, checkAddress("[2001:db8::1]:443", closed))
	require.NoError(t, checkAddress("127.0.0.1:80", testPolicy))
}

// TestHTTPClientRefuses covers the client every service sends through. It
// refuses a loopback address unless the policy permits it. It never follows
// a redirect.
func TestHTTPClientRefuses(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.RedirectHandler("http://example.com/", http.StatusFound))
	t.Cleanup(server.Close)

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, http.NoBody)
	require.NoError(t, err)

	_, err = httpClient(Policy{Services: nil, AllowPrivate: true, AllowLoopback: false}).Do(request) //nolint:bodyclose // It fails before any body.
	require.ErrorIs(t, err, ErrRefusedAddress)

	response, err := httpClient(testPolicy).Do(request)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	assert.Equal(t, http.StatusFound, response.StatusCode, "the redirect is not followed")
}
