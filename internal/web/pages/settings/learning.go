// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/learn"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// Learning keeps the learning settings. [learn.Learner] implements it.
type Learning interface {
	// SaveSettings replaces the learning settings.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - settings: the settings.
	//
	// Returns:
	//   - error: [learn.ErrInvalidSettings], or a failed statement.
	SaveSettings(ctx context.Context, actor string, settings learn.Settings) error

	// Settings returns the learning settings in force.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - learn.Settings: the settings.
	//   - error: a failed query.
	Settings(ctx context.Context) (learn.Settings, error)
}

// errUnreadable reports a form field that does not read as a number.
var errUnreadable = errors.New("a field does not read")

// learningNotices confirm each change after the page is drawn again.
var learningNotices = map[string]string{
	"saved": "Learning settings saved.",
}

// drawLearning writes the Learning page.
//
// Parameters:
//   - c: the request.
//   - status: the response's status code.
//   - notice: confirms a change, or is "".
//   - problem: explains a change that failed, or is "".
//   - typed: the form a refused change sent, or nil to show the settings in
//     force.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) drawLearning(
	c fiber.Ctx, status int, notice, problem string, typed *settingsUI.LearningForm,
) error {
	view, err := s.deps.Frame.Page(c, "Settings", "settings")
	if err != nil {
		return err
	}

	if typed == nil {
		settings, readErr := s.deps.Learning.Settings(c.Context())
		if readErr != nil {
			return fmt.Errorf("read the learning settings: %w", readErr)
		}

		form := learningFormOf(&settings)

		typed = &form
	}

	zone, _ := time.Now().Zone()

	typed.Zone = zone

	c.Status(status)

	return frame.Render(c, view.Shell, settingsUI.LearningPage(settingsUI.Learning{
		Notice: notice, Error: problem, CSRFToken: view.Shell.CSRFToken, Tabs: tabsOf("learning"), Form: *typed,
	}))
}

// saveLearning saves the learning settings from the form. A refused form
// draws the page again with what was sent.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to write or redirect.
func (s *Page) saveLearning(c fiber.Ctx) error {
	typed := settingsUI.LearningForm{
		Target: c.FormValue("target"), Margin: c.FormValue("margin"), Step: c.FormValue("step"),
		MinWindows: c.FormValue("minWindows"), At: c.FormValue("at"), Zone: "",
		Window: windowField(c.FormValue("windowDays")),
	}

	settings, err := learningOf(&typed)
	if err != nil {
		return s.drawLearning(c, fiber.StatusBadRequest, "", "Nothing was saved. "+problemOf(err), &typed)
	}

	err = s.deps.Learning.SaveSettings(c.Context(), authz.CallerOf(c).User.Subject, settings)
	if errors.Is(err, learn.ErrInvalidSettings) {
		return s.drawLearning(c, fiber.StatusBadRequest, "",
			"Nothing was saved. "+refusal.Sentence(err), &typed)
	}

	if err != nil {
		return fmt.Errorf("save the learning settings: %w", err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/learning?done=saved")
}

// showLearning draws the Learning page. ?done= names a change just made.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) showLearning(c fiber.Ctx) error {
	return s.drawLearning(c, fiber.StatusOK, learningNotices[c.Query("done")], "", nil)
}

// learningFormOf shows settings in the form.
//
// Parameters:
//   - settings: the settings.
//
// Returns:
//   - settingsUI.LearningForm: the form.
func learningFormOf(settings *learn.Settings) settingsUI.LearningForm {
	return settingsUI.LearningForm{
		Target: decimal(settings.Target), Margin: decimal(settings.Margin), Step: decimal(settings.Step),
		MinWindows: strconv.Itoa(settings.MinWindows), At: settings.At.String(), Zone: "",
		Window: windowField(strconv.Itoa(settings.WindowDays)),
	}
}

// learningOf reads the learning settings a form sent.
//
// Parameters:
//   - typed: the form.
//
// Returns:
//   - learn.Settings: the settings.
//   - error: [util.ErrTimeOfDay] for a time that does not read, or
//     errUnreadable for a number that does not.
func learningOf(typed *settingsUI.LearningForm) (learn.Settings, error) {
	at, err := util.ParseTimeOfDay(typed.At)
	if err != nil {
		return learn.Settings{}, fmt.Errorf("learning: %w", err)
	}

	target, targetErr := strconv.ParseFloat(typed.Target, 64)
	margin, marginErr := strconv.ParseFloat(typed.Margin, 64)
	step, stepErr := strconv.ParseFloat(typed.Step, 64)
	windowDays, windowErr := strconv.Atoi(typed.Window.Value)
	minWindows, minErr := strconv.Atoi(typed.MinWindows)

	if errors.Join(targetErr, marginErr, stepErr, windowErr, minErr) != nil {
		return learn.Settings{}, errUnreadable
	}

	return learn.Settings{
		At: at, Target: target, Margin: margin, Step: step, WindowDays: windowDays, MinWindows: minWindows,
	}, nil
}

// decimal writes a number without trailing zeros, such as "2.5" or "70".
//
// Parameters:
//   - value: the number.
//
// Returns:
//   - string: the number.
func decimal(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// problemOf says how to fix a form that does not read.
//
// Parameters:
//   - err: why it does not read.
//
// Returns:
//   - string: the sentence.
func problemOf(err error) string {
	if errors.Is(err, util.ErrTimeOfDay) {
		return "Enter a time such as 04:00."
	}

	return "Enter a number in each field."
}

// windowField offers how many days back learning may read.
//
// Parameters:
//   - value: the chosen number of days.
//
// Returns:
//   - settingsUI.Field: the field.
func windowField(value string) settingsUI.Field {
	choices := learn.WindowChoices()
	field := settingsUI.Field{
		Name: "windowDays", Label: "Window", Tip: "", Value: value,
		Options: make([]settingsUI.Option, 0, len(choices)),
	}

	for _, days := range choices {
		field.Options = append(field.Options, settingsUI.Option{
			Value: strconv.Itoa(days), Label: util.Counted(days, "day"),
		})
	}

	return field
}
