// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package pagetest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/extractors"
	"github.com/gofiber/fiber/v3/middleware/session"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame/mocks"
)

// Harness serves pages to one signed-in caller. Its requests share one
// browser session, as a browser's would.
type Harness struct {
	// App serves the pages.
	App *fiber.App

	// Users reads the caller's preferences.
	Users *mocks.MockUsers

	// Hub is the live state of Server.
	Hub *live.Hub

	// Frame builds each page's shell.
	Frame *frame.Frame

	// Configs holds Server's configuration.
	Configs control.Configs

	// cookies are the browser's cookies by name.
	cookies map[string]string

	// frameDeps are what Frame draws from.
	frameDeps frame.Deps

	// Caller is who every request comes from.
	Caller users.Caller

	// mu guards cookies.
	mu sync.Mutex

	// HandoffDue reports that Server's iDRAC still has to take the fans.
	HandoffDue bool
}

// Reply is a response with its body read.
type Reply struct {
	// Header are its headers.
	Header http.Header

	// Body is its body.
	Body string

	// Status is its status code.
	Status int
}

// The harness's server.
const (
	// Server is the name of the harness's one server.
	Server = "r730xd"

	// intervalSeconds is how often Server is read in seconds.
	intervalSeconds = 10

	// latestPercent is the fan speed of Server's latest sample.
	latestPercent = 12

	// latestUnix is when Server's latest sample was taken in Unix seconds.
	latestUnix = 1000

	// timeout bounds one request.
	timeout = 10 * time.Second

	// sessionCookie names the browser session's cookie.
	sessionCookie = "session"
)

// Config returns Server's configuration. Its three-point curve hands off at
// 75 °C. It also hands off when the inlet reaches 35 °C or the exhaust 65 °C.
//
// Returns:
//   - control.Config: the configuration.
//
//nolint:mnd // The numbers are the test server's configuration.
func Config() control.Config {
	return control.Config{
		Name:         Server,
		Sensors:      control.DefaultSensors(),
		PCIeCooling:  control.PCIeUnchanged,
		Anticipation: control.Anticipation{Trial: control.TrialOff, Ramp: 0, Lead: 0},
		InletHold:    control.InletHold{Trial: control.TrialOff, Hold: 0},
		Policy: control.Policy{
			Aggregate: control.AggregateMax, Curve: curve.Curve{
				{Temp: 50, Percent: 10},
				{Temp: 60, Percent: 20},
				{Temp: 74, Percent: 85},
			},
			InletOffsets: nil, SpreadLimit: 0, Hysteresis: 0, HandoffControlTemp: 75, HandoffInlet: 35,
			HandoffExhaust: 65,
			RequireInlet:   false, TruncateAverage: false,
		},
		Limits: control.Limits{
			ReassertEvery: 0, HandoffHold: 0, HandoffAfter: 0, MinPercent: 10, MaxPercent: 100, MaxFallPerMinute: 30,
			ReturnMargin: 0,
		},
		Interval: intervalSeconds * time.Second,
		Passive:  false,
	}
}

// New returns a harness whose caller has a role and the default preferences.
// Server's latest sample is a curve at 12%. It has no override.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//
// Returns:
//   - *Harness: the harness.
func New(t *testing.T, role auth.Role) *Harness {
	t.Helper()

	overrides := mocks.NewMockOverrides(t)
	overrides.EXPECT().Get(Server).Return(nil).Maybe()

	return NewWith(t, role, overrides)
}

// NewWith returns a harness whose frame reads overrides from a page's own
// mock. Its caller has a role and the default preferences. Server's latest
// sample is a curve at 12%.
//
// Parameters:
//   - t: the test.
//   - role: the caller's role.
//   - overrides: what the frame reads overrides from.
//
// Returns:
//   - *Harness: the harness.
func NewWith(t *testing.T, role auth.Role, overrides frame.Overrides) *Harness {
	t.Helper()

	harness := &Harness{
		App: fiber.New(), Users: mocks.NewMockUsers(t), cookies: map[string]string{}, mu: sync.Mutex{},
		frameDeps: frame.Deps{},
		Hub:       nil, HandoffDue: false, Frame: nil, Configs: control.Configs{Server: Config()},
		Caller: users.Caller{
			Access: access.DefaultPolicy(role), Via: users.ViaBrowser, LoginID: "login", TokenID: "",
			User: users.User{
				Created: time.Time{}, LastSeen: time.Time{}, Subject: string(role), Name: "Sam", Email: "", Role: role,
				GroupRole: role, RoleOverride: "", Disabled: false, Owner: false,
			},
			ReadOnly: false,
		},
	}

	harness.Hub = live.New([]live.Server{
		{Name: Server, IntervalSeconds: intervalSeconds, Passive: false, HandoffDue: false},
	}, func(string) bool { return harness.HandoffDue })
	harness.Hub.Record(Server, &control.Sample{
		Time: time.Unix(latestUnix, 0), ReadErr: nil, SendErr: nil, Power: nil, Override: nil, Mode: control.ModeManual,
		Command: control.Command{Reason: "", Mode: control.ModeManual, Percent: latestPercent, Send: true},
		Fans:    nil, Temperatures: nil, Misses: nil,
		Decision:     control.Decision{Reason: "", ControlTemp: 0, Temp: 0, Limit: 0, Percent: 0, Handoff: false},
		Readings:     control.Readings{CPUs: nil, Inlet: 0, Exhaust: 0, HasInlet: false, HasExhaust: false},
		ReadDuration: 0, Sent: false, Passive: false, Unsettled: false, Percent: latestPercent, Trial: nil, Ramp: nil,
		Expected: nil, Expired: nil,
	})
	harness.App.Use(session.New(session.Config{Extractor: extractors.FromCookie(sessionCookie)}))

	harness.Users.EXPECT().Preferences(mock.Anything, string(role)).Return(users.DefaultPreferences(), nil).Maybe()

	themes := mocks.NewMockThemes(t)
	themes.EXPECT().Pick(mock.Anything, mock.Anything).Return(Selection(), nil).Maybe()

	harness.frameDeps = frame.Deps{
		Users: harness.Users, Overrides: overrides, Themes: themes, Live: harness.Hub, Configs: harness.Configs,
		Inventory: nil,
	}
	harness.Frame = frame.New(harness.frameDeps)

	return harness
}

// Selection returns gpsu's own themes in the system mode.
//
// Returns:
//   - theme.Selection: the themes.
func Selection() theme.Selection {
	light, _ := theme.BuiltinTheme(theme.LightID)
	dark, _ := theme.BuiltinTheme(theme.DarkID)

	return theme.Selection{
		Light: &theme.Entry{Resolved: light.Resolve(), Theme: light, Hash: "light", CSS: nil},
		Dark:  &theme.Entry{Resolved: dark.Resolve(), Theme: dark, Hash: "dark", CSS: nil},
		Mode:  theme.ModeSystem,
	}
}

// Get requests a page.
//
// Parameters:
//   - t: the test.
//   - target: the path.
//
// Returns:
//   - Reply: the response.
func (h *Harness) Get(t *testing.T, target string) Reply {
	t.Helper()

	return h.Send(t, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))
}

// Post submits a form.
//
// Parameters:
//   - t: the test.
//   - target: the path.
//   - form: the form's fields.
//
// Returns:
//   - Reply: the response.
func (h *Harness) Post(t *testing.T, target string, form url.Values) Reply {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, strings.NewReader(form.Encode()))
	request.Header.Set(fiber.HeaderContentType, fiber.MIMEApplicationForm)

	return h.Send(t, request)
}

// Router returns a router that signs every request in as the caller.
//
// Returns:
//   - frame.Router: the router.
func (h *Harness) Router() frame.Router {
	return frame.NewRouter(h.App, func(c fiber.Ctx) error {
		authz.SetCaller(c, &h.Caller)

		return c.Next()
	})
}

// Send sends a request and reads the response.
//
// Parameters:
//   - t: the test.
//   - request: the request.
//
// Returns:
//   - Reply: the response.
func (h *Harness) Send(t *testing.T, request *http.Request) Reply {
	t.Helper()

	h.mu.Lock()

	for name, value := range h.cookies {
		//nolint:exhaustruct_v5,gosec // A request cookie carries only its name and value.
		request.AddCookie(&http.Cookie{Name: name, Value: value})
	}

	h.mu.Unlock()

	response, err := h.App.Test(request, fiber.TestConfig{Timeout: timeout})
	require.NoError(t, err)

	defer response.Body.Close()

	h.mu.Lock()

	for _, cookie := range response.Cookies() {
		h.cookies[cookie.Name] = cookie.Value
	}

	h.mu.Unlock()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	return Reply{Header: response.Header, Body: string(body), Status: response.StatusCode}
}

// UseInventory makes the frame list the servers an inventory keeps, running
// or not. Pages built after it see them.
//
// Parameters:
//   - inventory: the servers.
func (h *Harness) UseInventory(inventory frame.Inventory) {
	h.frameDeps.Inventory = inventory
	h.Frame = frame.New(h.frameDeps)
}
