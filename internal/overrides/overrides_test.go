// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overrides

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/overrides/mocks"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// logger collects warnings.
type logger struct {
	// warnings receives each warning's message.
	warnings chan string
}

// now is the fixed current time of the tests.
var now = time.Unix(1_000_000, 0)

// Debug discards a message.
func (logger) Debug(context.Context, string, ...any) {}

// Info discards a message.
func (logger) Info(context.Context, string, ...any) {}

// Warn records a message.
//
// Parameters:
//   - msg: the message.
func (l logger) Warn(_ context.Context, msg string, _ ...any) {
	l.warnings <- msg
}

// actorAs returns an actor of a role with its default policy.
//
// Parameters:
//   - role: the role.
//
// Returns:
//   - Actor: the actor.
func actorAs(role auth.Role) Actor {
	return Actor{Access: access.DefaultPolicy(role), Subject: string(role), Role: role}
}

// longest is the longest an override may last in the tests.
const longest = 24 * time.Hour

// newService returns a service over mocks. Its overrides last up to a day.
// The override form starts with half an hour. Handing all to the iDRAC lasts an
// hour.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - *Service: the service.
//   - *mocks.MockBook: its book.
//   - *mocks.MockAuditor: its audit log.
//   - logger: its logger.
func newService(t *testing.T) (*Service, *mocks.MockBook, *mocks.MockAuditor, logger) {
	t.Helper()

	book, audit, log := mocks.NewMockBook(t), mocks.NewMockAuditor(t), logger{warnings: make(chan string, 2)}
	bounds := mocks.NewMockBounds(t)
	bounds.EXPECT().Overrides(mock.Anything).Return(defaults.Overrides{
		Presets: []time.Duration{time.Hour / 2, time.Hour}, Start: time.Hour / 2, Longest: longest, HandAll: time.Hour,
	}, nil).Maybe()

	return New(Config{Book: book, Bounds: bounds, Audit: audit, Log: log, Now: func() time.Time { return now }}),
		book, audit, log
}

// TestSet covers setting overrides. Operators may set a fixed speed. Roles
// that may hand off may set a handoff. Each is audited with its actor.
// Invalid ones are refused.
func TestSet(t *testing.T) {
	t.Parallel()

	service, book, audit, _ := newService(t)
	fixed := Request{Kind: control.OverrideFixed, Duration: 2 * time.Hour, Percent: 40}
	handOff := Request{Kind: control.OverrideAuto, Duration: time.Hour, Percent: 0}

	book.EXPECT().Set(mock.Anything, "r730xd", &control.Override{
		Expires: now.Add(2 * time.Hour), Actor: "operator", Kind: control.OverrideFixed, Percent: 40,
	}).Return(nil).Once()
	audit.EXPECT().Audit(mock.Anything, store.Event{
		Time: now, Actor: "operator", Action: ActionSet, Server: "r730xd", Detail: "fixed 40% for 2h0m0s",
	}).Return(nil).Once()

	override, err := service.Set(t.Context(), actorAs(auth.RoleOperator), "r730xd", fixed)
	require.NoError(t, err)
	assert.Equal(t, now.Add(2*time.Hour), override.Expires)

	_, err = service.Set(t.Context(), actorAs(auth.RoleViewer), "r730xd", fixed)
	require.ErrorIs(t, err, ErrForbidden)

	_, err = service.Set(t.Context(), actorAs(auth.RoleViewer), "r730xd", handOff)
	require.ErrorIs(t, err, ErrForbidden)

	viewer := actorAs(auth.RoleViewer)
	viewer.Access.Grants[access.HandToIDRAC] = true

	book.EXPECT().Set(mock.Anything, "r730xd", mock.Anything).Return(nil).Once()
	audit.EXPECT().Audit(mock.Anything, mock.Anything).Return(nil).Once()

	_, err = service.Set(t.Context(), viewer, "r730xd", handOff)
	require.NoError(t, err)

	for _, duration := range []time.Duration{0, -time.Minute, longest + time.Second} {
		_, err = service.Set(t.Context(), actorAs(auth.RoleAdmin), "r730xd",
			Request{Kind: control.OverrideFixed, Duration: duration, Percent: 40})
		require.ErrorIs(t, err, ErrInvalid, "%+v", duration)
	}
}

// TestSetBoundsFail covers bounds that cannot be read. Nothing is set.
func TestSetBoundsFail(t *testing.T) {
	t.Parallel()

	bounds := mocks.NewMockBounds(t)
	bounds.EXPECT().Overrides(mock.Anything).Return(defaults.Overrides{}, errors.New("database gone"))

	service := New(Config{Book: mocks.NewMockBook(t), Bounds: bounds, Audit: nil, Log: nil, Now: time.Now})

	_, err := service.Set(t.Context(), actorAs(auth.RoleAdmin), "r730xd",
		Request{Kind: control.OverrideFixed, Duration: time.Hour, Percent: 40})
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrInvalid)

	require.Error(t, service.HandAll(t.Context(), actorAs(auth.RoleAdmin), []string{"r730xd"}))
}

// TestHandAll covers handing every server to the iDRAC. Each one gets an hour's
// handoff from the actor and not the override form's half hour. The audit log records each. A server that fails does
// not stop the next. The error names it. A role that may not hand off is refused
// before anything is set.
func TestHandAll(t *testing.T) {
	t.Parallel()

	service, book, audit, _ := newService(t)

	book.EXPECT().Set(mock.Anything, "r720", &control.Override{
		Expires: now.Add(time.Hour), Actor: "admin", Kind: control.OverrideAuto, Percent: 0,
	}).Return(errors.New("database gone")).Once()
	book.EXPECT().Set(mock.Anything, "r730xd", &control.Override{
		Expires: now.Add(time.Hour), Actor: "admin", Kind: control.OverrideAuto, Percent: 0,
	}).Return(nil).Once()
	audit.EXPECT().Audit(mock.Anything, store.Event{
		Time: now, Actor: "admin", Action: ActionSet, Server: "r730xd", Detail: "auto 0% for 1h0m0s",
	}).Return(nil).Once()

	err := service.HandAll(t.Context(), actorAs(auth.RoleAdmin), []string{"r720", "r730xd"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "r720: overrides: database gone")

	require.ErrorIs(t, service.HandAll(t.Context(), actorAs(auth.RoleViewer), []string{"r730xd"}), ErrForbidden)
}

// TestSetFailures covers an override the controller refuses and one the
// book cannot store.
func TestSetFailures(t *testing.T) {
	t.Parallel()

	service, book, _, _ := newService(t)
	request := Request{Kind: control.OverrideFixed, Duration: time.Hour, Percent: 400}

	book.EXPECT().Set(mock.Anything, "r730xd", mock.Anything).Return(control.ErrOverride).Once()
	book.EXPECT().Set(mock.Anything, "r730xd", mock.Anything).Return(errors.New("database gone")).Once()

	_, err := service.Set(t.Context(), actorAs(auth.RoleAdmin), "r730xd", request)
	require.ErrorIs(t, err, ErrInvalid)

	_, err = service.Set(t.Context(), actorAs(auth.RoleAdmin), "r730xd", request)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrInvalid)
}

// TestClear covers ending overrides. A role below operator may not end one.
// Each end is audited. A failure to record it is logged. A failure to store
// it is returned.
func TestClear(t *testing.T) {
	t.Parallel()

	service, book, audit, log := newService(t)

	require.ErrorIs(t, service.Clear(t.Context(), actorAs(auth.RoleViewer), "r730xd"), ErrForbidden)

	book.EXPECT().Clear(mock.Anything, "r730xd").Return(nil).Once()
	audit.EXPECT().Audit(mock.Anything, mock.MatchedBy(func(event store.Event) bool {
		return event.Action == ActionClear && event.Actor == "operator"
	})).Return(errors.New("database gone")).Once()

	require.NoError(t, service.Clear(t.Context(), actorAs(auth.RoleOperator), "r730xd"))
	assert.Equal(t, "Recording an audit event failed", <-log.warnings)

	book.EXPECT().Clear(mock.Anything, "r730xd").Return(errors.New("database gone")).Once()
	require.Error(t, service.Clear(t.Context(), actorAs(auth.RoleOperator), "r730xd"))

	book.EXPECT().Get("r730xd").Return(nil).Once()
	assert.Nil(t, service.Get("r730xd"))
}
