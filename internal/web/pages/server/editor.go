// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/revisions"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/live"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/chart"
	serverUI "github.com/nicholas-fedor/gpsu/internal/web/ui/server"
)

// draft is a curve as an admin typed it.
type draft struct {
	// reason says why the curve changes.
	reason string

	// refusal says why the server refused the draft, or is "".
	refusal string

	// fields are the points' fields in the order typed.
	fields []serverUI.PointField

	// reasonMissing marks a save without a reason.
	reasonMissing bool
}

// parsed is a draft read as numbers.
type parsed struct {
	// problem says what is wrong with the draft, or is "".
	problem string

	// points are the points that read, in the user's unit.
	points []chart.CurvePoint

	// invalid is the index of the point the problem names, or -1.
	invalid int
}

// Editor operations a button sends.
const (
	// opAdd adds a point after the last.
	opAdd = "add"

	// opRemove removes the point whose index follows it.
	opRemove = "remove:"

	// opSave saves the draft as a new revision.
	opSave = "save"
)

// Points a new point starts from.
const (
	// addedStep is how much warmer a new point is than the last.
	addedStep = 5

	// firstTemp is a new curve's first temperature in Celsius.
	firstTemp = 40

	// firstPercent is a new curve's first speed.
	firstPercent = 20
)

// editorID names the editor's chart within its page.
const editorID = "editor"

// errCurveForm reports a field that does not read as a number.
var errCurveForm = errors.New("not a number")

// editCurve applies one step to the draft a form sends. Saving stores it as
// a new revision. Typing redraws the preview alone. Every other step draws
// the page again.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 403 or 404, a failed statement, or a failure to write.
func (s *Page) editCurve(c fiber.Ctx) error {
	current := draftOf(c)
	op := c.FormValue("op")

	switch {
	case op == opSave:
		return s.saveCurve(c, &current)
	case op == opAdd:
		current.fields = append(current.fields, addedPoint(current.fields))
	case strings.HasPrefix(op, opRemove):
		index, err := strconv.Atoi(strings.TrimPrefix(op, opRemove))
		if err == nil && index >= 0 && index < len(current.fields) {
			current.fields = slices.Delete(current.fields, index, index+1)
		}
	case op == "" && browser.FromHTMX(c):
		return s.drawPreview(c, &current)
	default:
	}

	return s.drawEditor(c, &current)
}

// showEditor opens the editor on the curve the server runs.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404, a failed query, or a failure to write.
func (s *Page) showEditor(c fiber.Ctx) error {
	config, ok := s.deps.Configs.Config(c.Params("name"))
	if !ok {
		return fiber.ErrNotFound
	}

	running, err := s.deps.Curves.Get(c.Context(), config.Name)
	if err != nil {
		return fmt.Errorf("read the curve: %w", err)
	}

	view, err := s.deps.Frame.Page(c, config.Name, config.Name)
	if err != nil {
		return err
	}

	_, convert := view.Preferences.Degrees()
	current := draft{
		fields: make([]serverUI.PointField, 0, len(running.Active)), reason: "", refusal: "", reasonMissing: false,
	}

	for _, point := range running.Active {
		current.fields = append(current.fields, serverUI.PointField{
			Temp: chart.FormatValue(convert(point.Temp)), Percent: chart.FormatValue(point.Percent), Invalid: false,
		})
	}

	return s.drawEditor(c, &current)
}

// drawEditor writes the editor with a draft.
//
// Parameters:
//   - c: the request.
//   - current: the draft.
//
// Returns:
//   - error: a 404, a failed query, or a failure to write.
func (s *Page) drawEditor(c fiber.Ctx, current *draft) error {
	name := c.Params("name")

	view, err := s.deps.Frame.Page(c, name, name)
	if err != nil {
		return err
	}

	preview, read, err := s.previewOf(c, &view, current)
	if err != nil {
		return err
	}

	fields := slices.Clone(current.fields)
	if read.invalid >= 0 && read.invalid < len(fields) {
		fields[read.invalid].Invalid = true
	}

	degrees, _ := view.Preferences.Degrees()

	return frame.Render(c, view.Shell, serverUI.CurveEditorPage(serverUI.CurveEditor{
		Name: name, CSRFToken: view.Shell.CSRFToken, Reason: current.reason, ReasonMissing: current.reasonMissing,
		Unit: degrees, Points: fields, Preview: preview,
	}))
}

// drawPreview writes the editor's preview alone for htmx to swap.
//
// Parameters:
//   - c: the request.
//   - current: the draft.
//
// Returns:
//   - error: a 404, a failed query, or a failure to write.
func (s *Page) drawPreview(c fiber.Ctx, current *draft) error {
	name := c.Params("name")

	view, err := s.deps.Frame.Page(c, name, name)
	if err != nil {
		return err
	}

	preview, _, err := s.previewOf(c, &view, current)
	if err != nil {
		return err
	}

	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)

	err = serverUI.CurvePreviewCard(preview).Render(c.Context(), c.Response().BodyWriter())
	if err != nil {
		return fmt.Errorf("write the preview: %w", err)
	}

	return nil
}

// previewOf draws a draft over the curve the server runs.
//
// Parameters:
//   - c: the request.
//   - view: the page.
//   - current: the draft.
//
// Returns:
//   - serverUI.CurvePreview: the preview.
//   - parsed: the draft as numbers.
//   - error: a 404 or a failed query.
func (s *Page) previewOf(c fiber.Ctx, view *frame.Page, current *draft) (serverUI.CurvePreview, parsed, error) {
	config, ok := s.deps.Configs.Config(c.Params("name"))
	if !ok {
		return serverUI.CurvePreview{}, parsed{}, fiber.ErrNotFound
	}

	running, err := s.deps.Curves.Get(c.Context(), config.Name)
	if err != nil {
		return serverUI.CurvePreview{}, parsed{}, fmt.Errorf("read the curve: %w", err)
	}

	var latest *live.Sample

	if sample, read := s.deps.Live.Latest(config.Name); read {
		latest = &sample
	}

	degrees, convert := view.Preferences.Degrees()
	read := parse(current.fields, degrees)

	drawn := editorChart(&config, &running, latest, degrees, convert)

	drawn.Points = read.points

	preview := serverUI.CurvePreview{Chart: drawn, Problem: read.problem, Note: ""}
	if preview.Problem == "" && current.refusal != "" {
		preview.Problem = current.refusal
	}

	if running.State.Learning && !running.State.Pinned {
		preview.Note = "Learning is on and may adjust this curve."
	}

	return preview, read, nil
}

// saveCurve saves a draft as a new revision and returns to the server. A
// draft that does not read or that the server refuses is explained on the
// editor.
//
// Parameters:
//   - c: the request.
//   - current: the draft.
//
// Returns:
//   - error: a 403 or 404, a failed statement, or a failure to write.
func (s *Page) saveCurve(c fiber.Ctx, current *draft) error {
	view, err := s.deps.Frame.Page(c, c.Params("name"), c.Params("name"))
	if err != nil {
		return err
	}

	degrees, _ := view.Preferences.Degrees()
	read := parse(current.fields, degrees)

	if read.problem != "" || current.reason == "" {
		current.reasonMissing = current.reason == ""

		c.Status(fiber.StatusBadRequest)

		return s.drawEditor(c, current)
	}

	replacement := make(curve.Curve, 0, len(read.points))
	for _, point := range read.points {
		replacement = append(replacement, curve.Point{
			Temp: view.Preferences.Celsius(point.Temp), Percent: point.Percent,
		})
	}

	caller := authz.CallerOf(c)
	actor := revisions.Actor{Subject: caller.User.Subject, Role: caller.User.Role}

	_, err = s.deps.Curves.Save(c.Context(), actor, c.Params("name"), replacement, current.reason)

	switch {
	case err == nil:
		return c.Redirect().Status(fiber.StatusSeeOther).To("/servers/" + c.Params("name"))
	case errors.Is(err, revisions.ErrForbidden):
		return authz.ErrForbidden
	case errors.Is(err, revisions.ErrUnknownServer):
		return fiber.ErrNotFound
	case errors.Is(err, revisions.ErrInvalid):
		current.refusal = "Curve not saved. " + refusal.Sentence(err)

		c.Status(fiber.StatusBadRequest)

		return s.drawEditor(c, current)
	default:
		return fmt.Errorf("save the curve: %w", err)
	}
}

// addedPoint returns a point after the last. It is a little warmer and as
// fast.
//
// Parameters:
//   - fields: the points so far.
//
// Returns:
//   - serverUI.PointField: the new point.
func addedPoint(fields []serverUI.PointField) serverUI.PointField {
	added := serverUI.PointField{
		Temp: strconv.Itoa(firstTemp), Percent: strconv.Itoa(firstPercent), Invalid: false,
	}

	if len(fields) == 0 {
		return added
	}

	last := fields[len(fields)-1]

	temp, err := readNumber(last.Temp)
	if err == nil {
		added.Temp = chart.FormatValue(temp + addedStep)
	}

	_, err = readNumber(last.Percent)
	if err == nil {
		added.Percent = last.Percent
	}

	return added
}

// draftOf reads the draft a form sends. A field without its partner is kept
// empty.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - draft: the draft.
func draftOf(c fiber.Ctx) draft {
	args := c.Request().PostArgs()
	temps, percents := args.PeekMulti("temp"), args.PeekMulti("percent")
	current := draft{
		fields: make([]serverUI.PointField, 0, max(len(temps), len(percents))),
		reason: strings.TrimSpace(c.FormValue("reason")), refusal: "", reasonMissing: false,
	}

	for i := range max(len(temps), len(percents)) {
		field := serverUI.PointField{Temp: "", Percent: "", Invalid: false}

		if i < len(temps) {
			field.Temp = strings.TrimSpace(string(temps[i]))
		}

		if i < len(percents) {
			field.Percent = strings.TrimSpace(string(percents[i]))
		}

		current.fields = append(current.fields, field)
	}

	return current
}

// editorChart returns the chart the editor draws the draft on. The curve the
// server runs is drawn beneath it.
//
// Parameters:
//   - config: the server's configuration.
//   - running: the curve it runs.
//   - latest: its latest sample, or nil.
//   - degrees: the temperature unit's symbol.
//   - convert: converts a Celsius temperature to that unit.
//
// Returns:
//   - chart.Curve: the chart without the draft's points.
func editorChart(
	config *control.Config, running *revisions.View, latest *live.Sample, degrees string,
	convert func(float64) float64,
) chart.Curve {
	drawn := curveOf(config, running, latest, degrees, convert)

	drawn.Configured, drawn.ID, drawn.Label, drawn.ConfiguredLabel = drawn.Points, editorID, "Draft", "Current"

	return *drawn
}

// parse reads a draft's points. Points with both fields empty are skipped.
// It names the first problem in the user's unit.
//
// Parameters:
//   - fields: the points' fields.
//   - unit: the temperatures' unit.
//
// Returns:
//   - parsed: the points that read and the first problem.
func parse(fields []serverUI.PointField, unit string) parsed {
	read := parsed{problem: "", points: make([]chart.CurvePoint, 0, len(fields)), invalid: -1}

	for i, field := range fields {
		if field.Temp == "" && field.Percent == "" {
			continue
		}

		point, problem := readPoint(field, read.points, unit, i+1)
		if problem != "" && read.problem == "" {
			read.problem, read.invalid = problem, i
		}

		if point != nil {
			read.points = append(read.points, *point)
		}
	}

	if read.problem == "" && len(read.points) < 2 {
		read.problem = "A curve needs at least two points."
	}

	return read
}

// readPoint reads one point and checks it against the one before it.
//
// Parameters:
//   - field: the point's fields.
//   - before: the points that read so far.
//   - unit: the temperatures' unit.
//   - number: its number as the admin sees it.
//
// Returns:
//   - *chart.CurvePoint: the point, or nil when it does not read.
//   - string: what is wrong with it, or "".
func readPoint(
	field serverUI.PointField, before []chart.CurvePoint, unit string, number int,
) (*chart.CurvePoint, string) {
	temp, tempErr := readNumber(field.Temp)
	percent, percentErr := readNumber(field.Percent)

	if tempErr != nil || percentErr != nil {
		return nil, fmt.Sprintf("Point %d needs a temperature and a speed.", number)
	}

	return &chart.CurvePoint{Temp: temp, Percent: percent}, pointProblem(before, temp, percent, unit, number)
}

// pointProblem checks a point against the one before it.
//
// Parameters:
//   - before: the points that read so far.
//   - temp: the point's temperature.
//   - percent: its speed.
//   - unit: the temperatures' unit.
//   - number: its number as the admin sees it.
//
// Returns:
//   - string: what is wrong with it, or "".
func pointProblem(before []chart.CurvePoint, temp, percent float64, unit string, number int) string {
	if percent < curve.MinPercent || percent > curve.MaxPercent {
		return fmt.Sprintf("Point %d is %s %%. A speed is 0 to 100 %%.", number, chart.FormatValue(percent))
	}

	if len(before) == 0 {
		return ""
	}

	previous := before[len(before)-1]

	switch {
	case temp <= previous.Temp:
		return fmt.Sprintf("Point %d at %s %s is not warmer than %s %s.",
			number, chart.FormatValue(temp), unit, chart.FormatValue(previous.Temp), unit)
	case percent < previous.Percent:
		return fmt.Sprintf("Point %d lowers the speed from %s to %s %%.",
			number, chart.FormatValue(previous.Percent), chart.FormatValue(percent))
	default:
		return ""
	}
}

// readNumber reads a field as a number. A trailing unit is ignored.
//
// Parameters:
//   - text: the field.
//
// Returns:
//   - float64: the number.
//   - error: [errCurveForm] for a field that is not a number.
func readNumber(text string) (float64, error) {
	text = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(text), "%°CFcf "))

	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, fmt.Errorf("%q: %w", text, errCurveForm)
	}

	return value, nil
}
