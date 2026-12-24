// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"maps"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/learn"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// learningForm is a form that sets every learning setting.
var learningForm = url.Values{
	"target": {"65.5"}, "margin": {"5"}, "step": {"1"}, "windowDays": {"14"}, "minWindows": {"6"}, "at": {"02:30"},
}

// TestShowLearning covers the Learning page. It shows the settings in force
// and offers every window. A change just made is confirmed. Other roles are
// refused.
func TestShowLearning(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)

	reply := h.page.Get(t, "/settings/learning?done=saved")
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"Learning settings saved.", `aria-current="page">Learning<`, "Tune how curves learn from readings.",
		`name="target" value="70"`, `name="margin" value="3"`, `name="step" value="2"`, `name="minWindows" value="3"`,
		`<option value="7" selected>7 days</option>`, `<option value="90">90 days</option>`,
		`type="time" name="at" value="04:00"`, "Where learning runs",
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.Equal(t, http.StatusForbidden, newFixture(t, auth.RoleOperator).page.Get(t, "/settings/learning").Status)
}

// TestSaveLearning covers saving the learning settings. Saved settings are
// confirmed. A number or a time that does not read and settings out of
// bounds draw the page again with what was sent. A failed statement is an
// error.
func TestSaveLearning(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.learning.EXPECT().SaveSettings(mock.Anything, "admin", learn.Settings{
		At: util.TimeOfDay{Hour: 2, Minute: 30}, Target: 65.5, Margin: 5, Step: 1, WindowDays: 14, MinWindows: 6,
	}).Return(nil).Once()

	reply := h.page.Post(t, "/settings/learning", learningForm)
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/learning?done=saved", reply.Header.Get("Location"))

	for _, test := range []struct{ field, sent, want string }{
		{"target", "NaN", "Nothing was saved. Enter a number in each field."},
		{"margin", "NaN", "Nothing was saved. Enter a number in each field."},
		{"step", "Inf", "Nothing was saved. Enter a number in each field."},
		{"at", "soon", "Nothing was saved. Enter a time such as 04:00."},
	} {
		form := url.Values{}
		maps.Copy(form, learningForm)

		form.Set(test.field, test.sent)

		reply = h.page.Post(t, "/settings/learning", form)
		assert.Equal(t, http.StatusBadRequest, reply.Status, "%+v", test)
		assert.Contains(t, reply.Body, test.want, "%+v", test)
		assert.Contains(t, reply.Body, `value="`+test.sent+`"`, "the page keeps what was sent")
	}

	h.learning.EXPECT().SaveSettings(mock.Anything, "admin", mock.Anything).
		Return(refusal.Newf(learn.ErrInvalidSettings, "the target must be from 40 °C to 95 °C")).Once()

	reply = h.page.Post(t, "/settings/learning", learningForm)
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. The target must be from 40 °C to 95 °C.")
	assert.Contains(t, reply.Body, `<option value="14" selected>14 days</option>`)

	h.learning.EXPECT().SaveSettings(mock.Anything, "admin", mock.Anything).Return(errBroken).Once()

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/learning", learningForm).Status)
}

// TestShowLearningFails covers settings that cannot be read.
func TestShowLearningFails(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.learning.ExpectedCalls = nil
	h.learning.EXPECT().Settings(mock.Anything).Return(learn.Settings{}, errBroken)

	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/settings/learning").Status)
}
