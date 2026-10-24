// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package audit

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/users"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/credentials"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/ui"
	auditUI "github.com/nicholas-fedor/gpsu/internal/web/ui/audit"
)

// Events reads the audit log.
type Events interface {
	// CountEvents counts the events a query picks.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - query: the events to count.
	//
	// Returns:
	//   - int: how many there are.
	//   - error: a failed query.
	CountEvents(ctx context.Context, query store.EventQuery) (int, error)

	// Event returns one event.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - id: the event.
	//
	// Returns:
	//   - store.Event: the event.
	//   - error: [store.ErrNotFound], or a failed query.
	Event(ctx context.Context, id int64) (store.Event, error)

	// EventValues returns the distinct actors and actions in the log.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - actors: every actor, sorted.
	//   - actions: every action, sorted.
	//   - err: a failed query.
	EventValues(ctx context.Context) (actors, actions []string, err error)

	// QueryEvents returns the events a query picks with the newest first.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - query: the events to pick.
	//
	// Returns:
	//   - []store.Event: the events.
	//   - error: a failed query.
	QueryEvents(ctx context.Context, query store.EventQuery) ([]store.Event, error)
}

// Users names the users in the log.
type Users interface {
	// List returns every user.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []users.User: the users.
	//   - error: a failed query.
	List(ctx context.Context) ([]users.User, error)
}

// Deps are what the page draws from.
type Deps struct {
	// Frame builds the page's shell.
	Frame *frame.Frame

	// Events reads the audit log.
	Events Events

	// Users names the users.
	Users Users

	// Servers returns the names of the servers gpsu controls.
	Servers func() []string
}

// Page serves the Audit log page.
type Page struct {
	// deps are what the page draws from.
	deps Deps
}

// shownPage is the filters and the page of events shown.
type shownPage struct {
	// filters are the filters as read.
	filters auditUI.Filters

	// query picks the page's events.
	query store.EventQuery
}

// pageSize is how many events a page lists.
const pageSize = 50

// dateLayout is how a filter's dates are sent.
const dateLayout = time.DateOnly

// New returns the Audit log page.
//
// Parameters:
//   - deps: what it draws from.
//
// Returns:
//   - *Page: the page.
func New(deps Deps) *Page {
	return &Page{deps: deps}
}

// Register installs the page's routes. Only admins reach them.
//
// Parameters:
//   - router: where the routes go, behind the sign-in handlers.
func (s *Page) Register(router frame.Router) {
	admins := router.With(authz.RequireRole(auth.RoleAdmin))

	admins.Get("/audit", s.show)
	admins.Get("/audit/export", s.export)
}

// any reports a query that picks at least one event. A failed query picks none.
// That only hides a paging link.
//
// Parameters:
//   - c: the request.
//   - query: the query.
//
// Returns:
//   - bool: true when it picks an event.
func (s *Page) any(c fiber.Ctx, query *store.EventQuery) bool {
	events, err := s.deps.Events.QueryEvents(c.Context(), *query)

	return err == nil && len(events) > 0
}

// names maps each user's subject to their name.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - map[string]string: the names.
//   - error: a failed query.
func (s *Page) names(ctx context.Context) (map[string]string, error) {
	everyone, err := s.deps.Users.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}

	names := map[string]string{store.ActorDaemon: store.ActorDaemon, store.ActorCommandLine: store.ActorCommandLine}

	for _, user := range everyone {
		if user.Name != "" {
			names[user.Subject] = user.Name
		}
	}

	return names, nil
}

// paging links to the newer and older pages around the events shown.
//
// Parameters:
//   - c: the request.
//   - filters: the filters, as read.
//   - query: the query shown.
//   - events: the events shown, newest first.
//
// Returns:
//   - newer: the link to newer events, or "" when none are newer.
//   - older: the link to older events, or "" when none are older.
//
//nolint:nonamedreturns // Same-type returns need names.
func (s *Page) paging(
	c fiber.Ctx, filters *auditUI.Filters, query *store.EventQuery, events []store.Event,
) (newer, older string) {
	if len(events) == 0 {
		return "", ""
	}

	first, last := events[0].ID, events[len(events)-1].ID

	probe := *query

	probe.Before, probe.After, probe.Limit = 0, first, 1

	if s.any(c, &probe) {
		newer = linkWith(filters, "after", strconv.FormatInt(first, 10))
	}

	probe.Before, probe.After = last, 0

	if s.any(c, &probe) {
		older = linkWith(filters, "before", strconv.FormatInt(last, 10))
	}

	return newer, older
}

// show draws the page. The filters narrow the events. ?before= and ?after=
// page through them. ?event= shows one event's details.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for an unknown event, a failed query, or a failure to
//     write.
func (s *Page) show(c fiber.Ctx) error {
	view, err := s.deps.Frame.Page(c, "Audit log", "audit")
	if err != nil {
		return err
	}

	query, filters := queryOf(c, view.Preferences.Location())

	query.Limit = pageSize

	events, err := s.deps.Events.QueryEvents(c.Context(), query)
	if err != nil {
		return fmt.Errorf("query audit log: %w", err)
	}

	count, err := s.deps.Events.CountEvents(c.Context(), query)
	if err != nil {
		return fmt.Errorf("count audit log: %w", err)
	}

	names, err := s.names(c.Context())
	if err != nil {
		return err
	}

	page, err := s.view(c, events, names, filters, &view.Preferences)
	if err != nil {
		return err
	}

	page.Showing = fmt.Sprintf("Showing %d of %d events", len(events), count)

	shown := shownPage{filters: filters, query: query}

	page.Newer, page.Older = s.paging(c, &filters, &query, events)

	for i := range events {
		page.Rows = append(page.Rows, rowOf(&events[i], names, &view.Preferences, &shown, page.Selected))
	}

	return frame.Render(c, view.Shell, auditUI.Page(page))
}

// view builds the page around the filters and the selected event.
//
// Parameters:
//   - c: the request.
//   - events: the events shown.
//   - names: each user's name.
//   - filters: the filter form.
//   - preferences: the admin's preferences.
//
// Returns:
//   - auditUI.View: the page, without its rows.
//   - error: a 404 for an unknown event, or a failed query.
func (s *Page) view(
	c fiber.Ctx, events []store.Event, names map[string]string, filters auditUI.Filters,
	preferences *users.Preferences,
) (auditUI.View, error) {
	actors, actions, err := s.deps.Events.EventValues(c.Context())
	if err != nil {
		return auditUI.View{}, fmt.Errorf("read audit values: %w", err)
	}

	for _, actor := range actors {
		filters.Actors = append(filters.Actors, auditUI.Option{Value: actor, Label: nameOr(names, actor)})
	}

	for _, action := range actions {
		filters.Actions = append(filters.Actions, auditUI.Option{Value: action, Label: action})
	}

	for _, server := range s.deps.Servers() {
		filters.Servers = append(filters.Servers, auditUI.Option{Value: server, Label: server})
	}

	page := auditUI.View{
		Selected: nil, Filters: filters, Newer: "", Older: "", ExportCSV: exportLink(&filters, "csv"),
		ExportJSON: exportLink(&filters, "json"), Showing: "", Rows: make([]auditUI.Row, 0, len(events)),
	}

	if raw := c.Query("event"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return auditUI.View{}, fiber.ErrNotFound
		}

		event, err := s.deps.Events.Event(c.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return auditUI.View{}, fiber.ErrNotFound
		}

		if err != nil {
			return auditUI.View{}, fmt.Errorf("read event: %w", err)
		}

		page.Selected = detailOf(&event, names, preferences)
	}

	return page, nil
}

// detailOf builds one event's details.
//
// Parameters:
//   - event: the event.
//   - names: each user's name.
//   - preferences: the admin's preferences.
//
// Returns:
//   - *auditUI.Detail: the details.
func detailOf(event *store.Event, names map[string]string, preferences *users.Preferences) *auditUI.Detail {
	id := strconv.FormatInt(event.ID, 10)

	return &auditUI.Detail{
		Action: event.Action, Time: event.Time.In(preferences.Location()).Format("2006-01-02 15:04:05 MST"), ID: id,
		By: nameOr(names, event.Actor), Actor: event.Actor, Server: serverOr(event.Server), Detail: event.Detail,
		Link: "/audit?event=" + id + "&before=" + strconv.FormatInt(event.ID+1, 10), Tone: toneOf(event.Action),
	}
}

// exportLink links to the filtered events in a format.
//
// Parameters:
//   - filters: the filters, as read.
//   - format: "csv" or "json".
//
// Returns:
//   - string: the link.
func exportLink(filters *auditUI.Filters, format string) string {
	values := filterValues(filters)
	values.Set("format", format)

	return "/audit/export?" + values.Encode()
}

// filterValues returns the filters as a link's query. The query leaves out
// paging and a selection.
//
// Parameters:
//   - filters: the filters, as read.
//
// Returns:
//   - [url.Values]: the query.
func filterValues(filters *auditUI.Filters) url.Values {
	values := url.Values{}

	for key, value := range map[string]string{
		"q": filters.Search, "action": filters.Action, "server": filters.Server, "actor": filters.Actor,
		"from": filters.From, "to": filters.To,
	} {
		if value != "" {
			values.Set(key, value)
		}
	}

	return values
}

// linkWith links to the page with the filters and one more value.
//
// Parameters:
//   - filters: the filters, as read.
//   - key: the value's name.
//   - value: the value.
//
// Returns:
//   - string: the link.
func linkWith(filters *auditUI.Filters, key, value string) string {
	values := filterValues(filters)
	values.Set(key, value)

	return "/audit?" + values.Encode()
}

// nameOr returns a user's name. It returns the actor as recorded when the user
// is unknown.
//
// Parameters:
//   - names: each user's name.
//   - actor: the actor.
//
// Returns:
//   - string: the name.
func nameOr(names map[string]string, actor string) string {
	if name, ok := names[actor]; ok {
		return name
	}

	return actor
}

// queryOf reads a request's filters and paging.
//
// Parameters:
//   - c: the request.
//   - location: the time zone the dates are in.
//
// Returns:
//   - store.EventQuery: the query, without a limit.
//   - auditUI.Filters: the filter form as sent.
func queryOf(c fiber.Ctx, location *time.Location) (store.EventQuery, auditUI.Filters) {
	filters := auditUI.Filters{
		Search: strings.TrimSpace(c.Query("q")), Action: c.Query("action"), Server: c.Query("server"),
		Actor: c.Query("actor"), From: c.Query("from"), To: c.Query("to"), Actions: nil, Servers: nil, Actors: nil,
	}
	query := store.EventQuery{
		From: time.Time{}, To: time.Time{}, Actor: filters.Actor, Action: filters.Action, Server: filters.Server,
		Search: filters.Search, Before: 0, After: 0, Limit: 0,
	}

	from, err := time.ParseInLocation(dateLayout, filters.From, location)
	if err == nil {
		query.From = from
	} else {
		filters.From = ""
	}

	to, err := time.ParseInLocation(dateLayout, filters.To, location)
	if err == nil {
		query.To = to.AddDate(0, 0, 1).Add(-time.Millisecond)
	} else {
		filters.To = ""
	}

	query.Before = cursor(c.Query("before"))
	query.After = cursor(c.Query("after"))

	return query, filters
}

// rowOf builds one event's row.
//
// Parameters:
//   - event: the event.
//   - names: each user's name.
//   - preferences: the admin's preferences.
//   - shown: the filters and the page shown.
//   - selected: the event whose details show, or nil.
//
// Returns:
//   - auditUI.Row: the row.
func rowOf(
	event *store.Event, names map[string]string, preferences *users.Preferences, shown *shownPage,
	selected *auditUI.Detail,
) auditUI.Row {
	id := strconv.FormatInt(event.ID, 10)
	values := filterValues(&shown.filters)

	if shown.query.Before > 0 {
		values.Set("before", strconv.FormatInt(shown.query.Before, 10))
	}

	if shown.query.After > 0 {
		values.Set("after", strconv.FormatInt(shown.query.After, 10))
	}

	values.Set("event", id)

	return auditUI.Row{
		Href: "/audit?" + values.Encode(), Time: credentials.Stamp(event.Time, preferences), Action: event.Action,
		Server: serverOr(event.Server), Detail: event.Detail, By: nameOr(names, event.Actor),
		Tone: toneOf(event.Action), Selected: selected != nil && selected.ID == id,
	}
}

// cursor reads a paging cursor. The cursor is an event's ID.
//
// Parameters:
//   - raw: the cursor as sent.
//
// Returns:
//   - int64: the ID, or 0 for none or one that cannot be read.
func cursor(raw string) int64 {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0
	}

	return id
}

// serverOr returns a server's name. An event of no server gets a dash.
//
// Parameters:
//   - server: the server, or "".
//
// Returns:
//   - string: the name, or "–".
func serverOr(server string) string {
	if server == "" {
		return "–"
	}

	return server
}

// toneOf picks how an action's badge reads. Hand-offs warn. Overrides inform.
// Revocations and disabling stand out as critical.
//
// Parameters:
//   - action: the action.
//
// Returns:
//   - ui.Tone: the tone.
func toneOf(action string) ui.Tone {
	switch {
	case strings.Contains(action, "handoff"):
		return ui.ToneWarn
	case strings.Contains(action, "override"):
		return ui.ToneInfo
	case strings.Contains(action, "revoked"), strings.Contains(action, "disabled"):
		return ui.ToneCritical
	default:
		return ui.ToneNormal
	}
}

// subjectOf returns the signed-in admin's subject.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - string: the subject.
func subjectOf(c fiber.Ctx) string {
	return authz.CallerOf(c).User.Subject
}
