// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package signin

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Limits are the limits on signing in. A zero field in the limits an admin
// sets keeps its default.
type Limits struct {
	// IdleTimeout ends a browser login unused this long.
	IdleTimeout time.Duration

	// SessionLength ends a browser login this long after it began.
	SessionLength time.Duration

	// FirstWait is the wait after the free failures. It doubles with each
	// later failure.
	FirstWait time.Duration

	// LongestWait is the longest wait after failures.
	LongestWait time.Duration

	// Failures are how many failed sign-ins in a row a username may make
	// before it waits.
	Failures int

	// RequireSecondFactor makes every local account set up a second factor.
	// Admins with a local password need one either way.
	RequireSecondFactor bool
}

// Text is the limits as typed and as the settings table keeps them. An
// empty field keeps its default. Durations read like "12h".
type Text struct {
	// IdleTimeout is the idle timeout.
	IdleTimeout string `json:"idleTimeout,omitempty"`

	// SessionLength is the session length.
	SessionLength string `json:"sessionLength,omitempty"`

	// Failures are the failed sign-ins in a row before a wait.
	Failures string `json:"failures,omitempty"`

	// FirstWait is the first wait.
	FirstWait string `json:"firstWait,omitempty"`

	// LongestWait is the longest wait.
	LongestWait string `json:"longestWait,omitempty"`

	// RequireSecondFactor makes every local account set up a second factor.
	RequireSecondFactor bool `json:"requireSecondFactor,omitempty"`
}

// Default limits.
const (
	// defaultIdleTimeout is the default idle timeout.
	defaultIdleTimeout = 12 * time.Hour

	// defaultSessionLength is the default session length.
	defaultSessionLength = 7 * 24 * time.Hour

	// defaultFailures is the default number of free failures.
	defaultFailures = 5

	// defaultFirstWait is the default first wait.
	defaultFirstWait = 30 * time.Second

	// defaultLongestWait is the default longest wait.
	defaultLongestWait = 15 * time.Minute
)

// Bounds of the limits.
const (
	// MaxIdleTimeout is the longest idle timeout an admin may set. The web
	// server's sessions last at most this long unused.
	MaxIdleTimeout = 30 * 24 * time.Hour

	// MaxSessionLength is the longest session length an admin may set. The
	// web server's sessions last at most this long.
	MaxSessionLength = 90 * 24 * time.Hour

	// minIdleTimeout is the shortest idle timeout.
	minIdleTimeout = 5 * time.Minute

	// minSessionLength is the shortest session length.
	minSessionLength = time.Hour

	// maxFailures is the most free failures.
	maxFailures = 20

	// minFirstWait is the shortest first wait.
	minFirstWait = time.Second

	// maxFirstWait is the longest first wait.
	maxFirstWait = 10 * time.Minute

	// maxLongestWait is the longest wait an admin may set. It stays well
	// under the day after which a username's failures are forgotten.
	maxLongestWait = time.Hour
)

// ErrInvalid reports limits outside their bounds. Its message says what to
// fix.
var ErrInvalid = errors.New("signin: invalid limits")

// Defaults returns the default limits.
//
// Returns:
//   - Limits: the defaults.
func Defaults() Limits {
	return Limits{
		IdleTimeout: defaultIdleTimeout, SessionLength: defaultSessionLength, FirstWait: defaultFirstWait,
		LongestWait: defaultLongestWait, Failures: defaultFailures, RequireSecondFactor: false,
	}
}

// Expiry returns when a browser login ends. It ends the idle timeout after
// its last use or the session length after it began, whichever is earlier.
//
// Parameters:
//   - created: when the login began.
//   - lastSeen: when it was last used.
//
// Returns:
//   - [time.Time]: when it ends.
func (l Limits) Expiry(created, lastSeen time.Time) time.Time {
	idle, whole := lastSeen.Add(l.IdleTimeout), created.Add(l.SessionLength)
	if idle.Before(whole) {
		return idle
	}

	return whole
}

// Text writes the limits as text. A zero limit is empty.
//
// Returns:
//   - Text: the limits.
func (l Limits) Text() Text {
	duration := func(value time.Duration) string {
		if value == 0 {
			return ""
		}

		return util.FormatDuration(value)
	}

	failures := ""
	if l.Failures != 0 {
		failures = strconv.Itoa(l.Failures)
	}

	return Text{
		IdleTimeout: duration(l.IdleTimeout), SessionLength: duration(l.SessionLength), Failures: failures,
		FirstWait: duration(l.FirstWait), LongestWait: duration(l.LongestWait),
		RequireSecondFactor: l.RequireSecondFactor,
	}
}

// Wait returns how long a username waits after failures in a row. The first
// wait doubles with each failure after it. It never passes the longest wait.
//
// Parameters:
//   - failures: the failures in a row.
//
// Returns:
//   - [time.Duration]: the wait, or 0 within the free failures.
func (l Limits) Wait(failures int) time.Duration {
	if failures < l.Failures {
		return 0
	}

	wait := l.FirstWait
	for range failures - l.Failures {
		if wait >= l.LongestWait {
			break
		}

		wait *= 2
	}

	return min(wait, l.LongestWait)
}

// check reports set limits whose values in force fall outside their bounds.
//
// Returns:
//   - error: [ErrInvalid] saying what to fix.
func (l Limits) check() error {
	if l.IdleTimeout < 0 || l.SessionLength < 0 || l.FirstWait < 0 || l.LongestWait < 0 || l.Failures < 0 {
		return refusal.Newf(ErrInvalid, "a limit can't be negative")
	}

	inForce := l.withDefaults()

	for _, bound := range []struct {
		name          string
		value, lo, hi time.Duration
	}{
		{"idle timeout", inForce.IdleTimeout, minIdleTimeout, MaxIdleTimeout},
		{"session length", inForce.SessionLength, max(minSessionLength, inForce.IdleTimeout), MaxSessionLength},
		{"first wait", inForce.FirstWait, minFirstWait, maxFirstWait},
		{"longest wait", inForce.LongestWait, inForce.FirstWait, maxLongestWait},
	} {
		if bound.value < bound.lo || bound.value > bound.hi {
			return refusal.Newf(ErrInvalid, "the %s must be from %s to %s", bound.name,
				util.FormatDuration(bound.lo), util.FormatDuration(bound.hi))
		}
	}

	if inForce.Failures > maxFailures {
		return refusal.Newf(ErrInvalid, "failures before a wait must be from 1 to %d", maxFailures)
	}

	return nil
}

// withDefaults fills each unset limit with its default.
//
// Returns:
//   - Limits: the limits in force.
func (l Limits) withDefaults() Limits {
	defaults := Defaults()

	for _, field := range []struct{ value, fallback *time.Duration }{
		{&l.IdleTimeout, &defaults.IdleTimeout},
		{&l.SessionLength, &defaults.SessionLength},
		{&l.FirstWait, &defaults.FirstWait},
		{&l.LongestWait, &defaults.LongestWait},
	} {
		if *field.value == 0 {
			*field.value = *field.fallback
		}
	}

	if l.Failures == 0 {
		l.Failures = defaults.Failures
	}

	return l
}

// Limits reads the limits from text. Spaces around a value are ignored. An
// empty field is zero.
//
// Returns:
//   - Limits: the limits.
//   - error: [ErrInvalid] naming the value that does not read.
func (t Text) Limits() (Limits, error) {
	limits := Limits{
		IdleTimeout: 0, SessionLength: 0, FirstWait: 0, LongestWait: 0, Failures: 0,
		RequireSecondFactor: t.RequireSecondFactor,
	}

	for _, field := range []struct {
		target *time.Duration
		name   string
		text   string
	}{
		{&limits.IdleTimeout, "idle timeout", t.IdleTimeout},
		{&limits.SessionLength, "session length", t.SessionLength},
		{&limits.FirstWait, "first wait", t.FirstWait},
		{&limits.LongestWait, "longest wait", t.LongestWait},
	} {
		text := strings.TrimSpace(field.text)
		if text == "" {
			continue
		}

		value, err := util.ParsePositiveDuration(text)
		if err != nil {
			return Limits{}, refusal.Newf(ErrInvalid, "enter the %s as a duration such as 12h", field.name)
		}

		*field.target = value
	}

	text := strings.TrimSpace(t.Failures)
	if text != "" {
		failures, err := strconv.Atoi(text)
		if err != nil || failures <= 0 {
			return Limits{}, refusal.Newf(ErrInvalid, "enter failures before a wait as a whole number")
		}

		limits.Failures = failures
	}

	return limits, nil
}
