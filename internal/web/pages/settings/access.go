// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// Access reads and changes what each role may do.
type Access interface {
	// Reset drops every change, back to the defaults.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//
	// Returns:
	//   - error: a failed statement.
	Reset(ctx context.Context, actor string) error

	// Save replaces the changes to the defaults.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - settings: the changes.
	//
	// Returns:
	//   - error: [access.ErrInvalid] describing the first problem, or a
	//     failed statement.
	Save(ctx context.Context, actor string, settings access.Settings) error

	// Table returns every role's policy and the limits as they apply now.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - access.Table: the policies and limits.
	//   - error: a failed query.
	Table(ctx context.Context) (access.Table, error)
}

// group is a group of the access table's capabilities.
type group struct {
	// label names it.
	label string

	// capabilities are its capabilities, in order.
	capabilities []access.Capability
}

// limitFields name the limits' form fields.
const (
	// fieldDashboards is the dashboards per user.
	fieldDashboards = "dashboards"

	// fieldWidgets is the widgets per dashboard.
	fieldWidgets = "widgets"

	// fieldSeries is the series per chart.
	fieldSeries = "series"
)

// groups are the access table's groups, in order. Each capability is in one.
var groups = []group{
	{label: "Dashboards", capabilities: []access.Capability{
		access.SeeSharedDashboards, access.BuildDashboards, access.ShareDashboards,
	}},
	{label: "What they can chart", capabilities: []access.Capability{
		access.ChartReadings, access.ChartControl, access.SeeOverrideActors, access.SeeConnection,
	}},
	{label: "Fan control", capabilities: []access.Capability{access.HandToIDRAC}},
	{label: "API tokens", capabilities: []access.Capability{access.CreateTokens}},
}

// tips say more about the capabilities whose labels leave questions.
//
//exhaustive:ignore
var tips = map[access.Capability]string{
	access.SeeOverrideActors: "Without it, an override shows what it does but not who set it.",
	access.SeeConnection:     "IPMI read times, errors, and BMC firmware.",
	access.HandToIDRAC:       "Hands a server's fans to the iDRAC for a while. Operators always may.",
}

// accessNotices confirm each change after the page is drawn again.
var accessNotices = map[string]string{
	"saved": "Settings saved. They apply on each user's next request.",
	"reset": "Every role is back to its defaults.",
}

// configured are the roles an admin may change.
var configured = []auth.Role{auth.RoleViewer, auth.RoleOperator}

// errBadAccess refuses a form that cannot be read.
var errBadAccess = errors.New("a limit is not a whole number")

// drawAccess writes the Access page.
//
// Parameters:
//   - c: the request.
//   - status: the response's status code.
//   - notice: confirms a change, or is "".
//   - problem: explains a change that failed, or is "".
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) drawAccess(c fiber.Ctx, status int, notice, problem string) error {
	view, err := s.deps.Frame.Page(c, "Settings", "settings")
	if err != nil {
		return err
	}

	table, err := s.deps.Access.Table(c.Context())
	if err != nil {
		return fmt.Errorf("read access: %w", err)
	}

	policies := make(map[auth.Role]access.Policy, len(table.Policies))
	for _, policy := range table.Policies {
		policies[policy.Role] = policy
	}

	page := settingsUI.Access{
		Notice: notice, Error: problem, CSRFToken: view.Shell.CSRFToken, Tabs: tabsOf("access"),
		Groups: groupsOf(policies), Limits: limitsOf(table.Limits), Changed: table.Changed,
	}

	c.Status(status)

	return frame.Render(c, view.Shell, settingsUI.AccessPage(page))
}

// resetAccess drops every change to the defaults.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to redirect.
func (s *Page) resetAccess(c fiber.Ctx) error {
	err := s.deps.Access.Reset(c.Context(), authz.CallerOf(c).User.Subject)
	if err != nil {
		return fmt.Errorf("reset access: %w", err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/access?done=reset")
}

// saveAccess saves the Access form. A form the service refuses is explained
// on the page.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to write.
func (s *Page) saveAccess(c fiber.Ctx) error {
	settings, err := settingsOf(c)
	if err == nil {
		err = s.deps.Access.Save(c.Context(), authz.CallerOf(c).User.Subject, settings)
	}

	if errors.Is(err, errBadAccess) || errors.Is(err, access.ErrInvalid) {
		return s.drawAccess(c, fiber.StatusBadRequest, "", "Nothing was saved. "+sentence(err))
	}

	if err != nil {
		return fmt.Errorf("save access: %w", err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/access?done=saved")
}

// showAccess draws the Access page. ?done= names a change just made.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) showAccess(c fiber.Ctx) error {
	return s.drawAccess(c, fiber.StatusOK, accessNotices[c.Query("done")], "")
}

// cellOf builds one role's cell for one capability. A capability the role
// decides shows as fixed text.
//
// Parameters:
//   - policy: the role's policy.
//   - capability: the capability.
//
// Returns:
//   - settingsUI.Cell: the cell.
func cellOf(policy *access.Policy, capability access.Capability) settingsUI.Cell {
	if !access.Configurable(policy.Role, capability) {
		if policy.Can(capability) {
			return fixed("Always")
		}

		return fixed("Never")
	}

	return toggle(string(policy.Role)+"."+string(capability), policy.Can(capability))
}

// groupsOf builds the access table from each role's policy.
//
// Parameters:
//   - policies: each role's policy.
//
// Returns:
//   - []settingsUI.Group: the table's groups.
func groupsOf(policies map[auth.Role]access.Policy) []settingsUI.Group {
	viewer, operator := policies[auth.RoleViewer], policies[auth.RoleOperator]
	shown := make([]settingsUI.Group, 0, len(groups))

	for _, entry := range groups {
		rows := make([]settingsUI.Row, 0, len(entry.capabilities)+1)

		for _, capability := range entry.capabilities {
			rows = append(rows, settingsUI.Row{
				ID: string(capability), Label: capability.Label(), Tip: tips[capability],
				Viewer: cellOf(&viewer, capability), Operator: cellOf(&operator, capability),
			})
		}

		switch entry.label {
		case "What they can chart":
			rows = append(rows, rangeRow(&viewer, &operator))
		case "Fan control":
			rows = append([]settingsUI.Row{{
				ID: "overrides", Label: "Set and end overrides", Tip: "",
				Viewer: fixed("Never"), Operator: fixed("Always"),
			}}, rows...)
		case "API tokens":
			rows = append(rows, tokenRow(&operator))
		default:
		}

		shown = append(shown, settingsUI.Group{Label: entry.label, Rows: rows})
	}

	return shown
}

// limitsOf builds the limits' fields.
//
// Parameters:
//   - limits: the limits.
//
// Returns:
//   - []settingsUI.Limit: the fields.
func limitsOf(limits access.Limits) []settingsUI.Limit {
	bounds := access.MaxLimits()

	return []settingsUI.Limit{
		{
			Name: fieldDashboards, Label: "Dashboards per user", Value: limits.DashboardsPerUser,
			Max: bounds.DashboardsPerUser,
		},
		{
			Name: fieldWidgets, Label: "Widgets per dashboard", Value: limits.WidgetsPerDashboard,
			Max: bounds.WidgetsPerDashboard,
		},
		{Name: fieldSeries, Label: "Series per chart", Value: limits.SeriesPerChart, Max: bounds.SeriesPerChart},
	}
}

// rangeRow builds the row of each role's longest chart range.
//
// Parameters:
//   - viewer: the viewer's policy.
//   - operator: the operator's policy.
//
// Returns:
//   - settingsUI.Row: the row.
func rangeRow(viewer, operator *access.Policy) settingsUI.Row {
	options := make([]settingsUI.Option, 0, len(access.Ranges()))
	for _, span := range access.Ranges() {
		options = append(options, settingsUI.Option{Value: string(span), Label: span.Label()})
	}

	return settingsUI.Row{
		ID: "range", Label: "Longest time range", Tip: "How far back charts and the API may read.",
		Viewer:   choice("viewer.range", string(viewer.LongestRange), options),
		Operator: choice("operator.range", string(operator.LongestRange), options),
	}
}

// sentence turns a refusal into a sentence for the page.
//
// Parameters:
//   - err: the refusal.
//
// Returns:
//   - string: the reason.
func sentence(err error) string {
	reason := strings.TrimPrefix(err.Error(), access.ErrInvalid.Error()+": ")

	return strings.ToUpper(reason[:1]) + reason[1:] + "."
}

// settingsOf reads the Access form. A switch left off is sent as nothing, so
// every switch the form shows is read as on or off.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - access.Settings: the changes.
//   - error: [errBadAccess] for a limit that is not a whole number.
func settingsOf(c fiber.Ctx) (access.Settings, error) {
	settings := access.Settings{Roles: make(map[auth.Role]access.Override, len(configured)), Limits: nil}

	for _, role := range configured {
		override := access.Override{
			Grants: make(map[access.Capability]bool), LongestRange: access.Range(c.FormValue(string(role) + ".range")),
			TokenAccess: "",
		}

		for _, capability := range access.Capabilities() {
			if access.Configurable(role, capability) {
				override.Grants[capability] = c.FormValue(string(role)+"."+string(capability)) == "on"
			}
		}

		if role == auth.RoleOperator {
			override.TokenAccess = access.TokenAccess(c.FormValue("operator.tokens"))
		}

		settings.Roles[role] = override
	}

	limits := access.Limits{DashboardsPerUser: 0, WidgetsPerDashboard: 0, SeriesPerChart: 0}

	for field, target := range map[string]*int{
		fieldDashboards: &limits.DashboardsPerUser, fieldWidgets: &limits.WidgetsPerDashboard,
		fieldSeries: &limits.SeriesPerChart,
	} {
		value, err := strconv.Atoi(strings.TrimSpace(c.FormValue(field)))
		if err != nil {
			return access.Settings{}, errBadAccess
		}

		*target = value
	}

	settings.Limits = &limits

	return settings, nil
}

// tokenRow builds the row of what each role's tokens may do.
//
// Parameters:
//   - operator: the operator's policy.
//
// Returns:
//   - settingsUI.Row: the row.
func tokenRow(operator *access.Policy) settingsUI.Row {
	return settingsUI.Row{
		ID: "tokens", Label: "Token access", Tip: "What a token does: read only, or act with its owner's role.",
		Viewer: fixed("Read only"),
		Operator: choice("operator.tokens", string(operator.TokenAccess), []settingsUI.Option{
			{Value: string(access.TokenRead), Label: "Read only"},
			{Value: string(access.TokenRole), Label: "Their role"},
		}),
	}
}

// choice returns a select cell.
//
// Parameters:
//   - name: the form field it sends.
//   - value: the chosen value.
//   - options: the choices.
//
// Returns:
//   - settingsUI.Cell: the cell.
func choice(name, value string, options []settingsUI.Option) settingsUI.Cell {
	return settingsUI.Cell{Kind: settingsUI.CellSelect, Name: name, Value: value, Text: "", Options: options, On: false}
}

// fixed returns a cell of text the role decides.
//
// Parameters:
//   - text: the text.
//
// Returns:
//   - settingsUI.Cell: the cell.
func fixed(text string) settingsUI.Cell {
	return settingsUI.Cell{Kind: settingsUI.CellFixed, Name: "", Value: "", Text: text, Options: nil, On: false}
}

// toggle returns a switch cell.
//
// Parameters:
//   - name: the form field it sends.
//   - on: whether the switch is on.
//
// Returns:
//   - settingsUI.Cell: the cell.
func toggle(name string, on bool) settingsUI.Cell {
	return settingsUI.Cell{Kind: settingsUI.CellSwitch, Name: name, Value: "", Text: "", Options: nil, On: on}
}
