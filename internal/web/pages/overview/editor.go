// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/widgets"
	overviewUI "github.com/nicholas-fedor/gpsu/internal/web/ui/overview"
)

// seriesSeparator joins a series' metric and key in the form.
const seriesSeparator = "|"

// categories name each category of series in the order the editor lists them.
var categories = []struct {
	// category is the category.
	category charts.Category

	// label names it.
	label string
}{
	{charts.CategoryTemperatures, "Temperatures"},
	{charts.CategoryFans, "Fans"},
	{charts.CategoryPower, "Power"},
	{charts.CategoryConnection, "Connection"},
}

// editorOf builds the editor of one widget.
//
// Parameters:
//   - ctx: cancellation.
//   - policy: the caller's role's policy.
//   - widget: the widget.
//   - isNew: whether the widget is not yet on the dashboard.
//
// Returns:
//   - *overviewUI.Editor: the editor.
//   - error: a failure to list the server's series.
func (s *Page) editorOf(
	ctx context.Context, policy access.Policy, widget *dashboards.Widget, isNew bool,
) (*overviewUI.Editor, error) {
	editor := &overviewUI.Editor{
		ID: widget.ID, Type: string(widget.Type), Title: widget.Title, Server: widget.Server,
		Range: string(widget.Range), Servers: nil, Ranges: nil, Groups: nil, HandoffLines: widget.Options.HandoffLines,
		ShadeIDRAC: widget.Options.ShadeIDRAC, ShadeAnticipation: widget.Options.ShadeAnticipation,
		Band: widget.Options.Band, New: isNew,
	}

	for _, server := range s.deps.Servers() {
		editor.Servers = append(editor.Servers, overviewUI.Choice{Value: server, Label: server})
	}

	for _, span := range access.Ranges() {
		if policy.Allows(span) {
			editor.Ranges = append(editor.Ranges, overviewUI.Choice{Value: string(span), Label: span.Label()})
		}
	}

	if widget.Server == "" {
		return editor, nil
	}

	catalog, err := s.deps.Widgets.Charts.Catalog(ctx, widget.Server, policy)
	if err != nil {
		return nil, fmt.Errorf("list series: %w", err)
	}

	for _, entry := range categories {
		group := overviewUI.MetricGroup{Label: entry.label, Metrics: nil}

		for i := range catalog {
			info := &catalog[i]
			if info.Category != entry.category {
				continue
			}

			ref := dashboards.SeriesRef{Metric: info.Metric, Key: info.Key}

			group.Metrics = append(group.Metrics, overviewUI.Metric{
				Value: string(info.Metric) + seriesSeparator + info.Key, Label: widgets.Label(info),
				Chosen: slices.Contains(widget.Series, ref),
			})
		}

		if len(group.Metrics) > 0 {
			editor.Groups = append(editor.Groups, group)
		}
	}

	return editor, nil
}

// editorStep runs a step of the widget editor. Adding or editing opens it.
// Choosing a server lists that server's series. Applying puts the widget in
// the draft and closes the editor.
//
// Parameters:
//   - c: the request.
//   - id: the dashboard.
//   - draft: the dashboard being edited.
//   - op: the step.
//   - target: the widget's ID.
//
// Returns:
//   - error: a failure to list the series, or to write.
func (s *Page) editorStep(c fiber.Ctx, id string, draft *dashboards.Draft, op, target string) error {
	at := slices.IndexFunc(draft.Layout.Widgets, func(widget dashboards.Widget) bool { return widget.ID == target })

	var widget dashboards.Widget

	switch {
	case op == "add":
		widget = s.blankWidget(authz.CallerOf(c).Access)
	case at >= 0:
		widget = draft.Layout.Widgets[at]
	default:
		widget = s.blankWidget(authz.CallerOf(c).Access)
		widget.ID = target
	}

	if op == "pick" || op == "apply" {
		widget = fromEditor(c, widget)
	}

	if op == "apply" {
		if at >= 0 {
			draft.Layout.Widgets[at] = widget
		} else {
			draft.Layout.Widgets = append(draft.Layout.Widgets, widget)
		}

		return s.drawEdit(c, id, draft, nil, "")
	}

	editor, err := s.editorOf(c.Context(), authz.CallerOf(c).Access, &widget, at < 0)
	if err != nil {
		return err
	}

	return s.drawEdit(c, id, draft, editor, "")
}

// blankWidget returns a new chart widget of the first server. Its range is the
// longest up to a day that the caller's role may chart.
//
// Parameters:
//   - policy: the caller's role's policy.
//
// Returns:
//   - dashboards.Widget: the widget.
func (s *Page) blankWidget(policy access.Policy) dashboards.Widget {
	widget := dashboards.Widget{
		ID: newID(), Type: dashboards.WidgetChart, Title: "", Server: "", Height: newHeight, Range: access.RangeHour,
		Series: nil, Width: newWidth,
		Options: dashboards.Options{HandoffLines: false, ShadeIDRAC: false, ShadeAnticipation: false, Band: false},
	}

	if servers := s.deps.Servers(); len(servers) > 0 {
		widget.Server = servers[0]
	}

	if policy.Allows(access.RangeDay) {
		widget.Range = access.RangeDay
	}

	return widget
}

// fromEditor reads the editor's fields over a widget. Its ID and size stay.
//
// Parameters:
//   - c: the request.
//   - widget: the widget.
//
// Returns:
//   - dashboards.Widget: the widget as edited.
func fromEditor(c fiber.Ctx, widget dashboards.Widget) dashboards.Widget {
	widget.Type = dashboards.WidgetType(c.FormValue("editor.type", string(widget.Type)))
	widget.Title = strings.TrimSpace(c.FormValue("editor.title"))
	widget.Server = c.FormValue("editor.server", widget.Server)
	widget.Range = access.Range(c.FormValue("editor.range", string(widget.Range)))
	widget.Options = dashboards.Options{
		HandoffLines: c.FormValue("editor.handoffLines") == "on", ShadeIDRAC: c.FormValue("editor.shadeIdrac") == "on",
		ShadeAnticipation: c.FormValue("editor.shadeAnticipation") == "on", Band: c.FormValue("editor.band") == "on",
	}
	widget.Series = nil

	for _, value := range c.Request().PostArgs().PeekMulti("editor.series") {
		metric, key, _ := strings.Cut(string(value), seriesSeparator)

		widget.Series = append(widget.Series, dashboards.SeriesRef{Metric: store.Metric(metric), Key: key})
	}

	return widget
}
