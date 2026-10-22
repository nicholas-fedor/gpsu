// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
)

// ceiling is the configuration's cap on the longest override in the tests.
const ceiling = 24 * time.Hour

// defaultsForm returns a Defaults form that offers two override presets and
// two token lifetimes.
//
// Returns:
//   - url.Values: the form.
func defaultsForm() url.Values {
	return url.Values{
		fieldPresets: {"4h0m0s", "1h0m0s"}, fieldStart: {"1h0m0s"}, fieldLongest: {"12h0m0s"}, fieldHandAll: {"2h0m0s"},
		fieldLifetimes: {"720h0m0s", "24h0m0s"}, fieldLifetime: {"24h0m0s"}, fieldWarning: {"72h0m0s"},
	}
}

// TestShowDefaults covers the Defaults page drawn from the built-in
// defaults. Each offered choice is checked. Each field selects its current
// choice. The longest override names the configuration's cap. A change just
// made is confirmed.
func TestShowDefaults(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.defaults.EXPECT().Get(mock.Anything).Return(defaults.Builtin(ceiling), nil)
	h.defaults.EXPECT().Choices().Return(defaults.ChoicesUnder(ceiling))

	reply := h.page.Get(t, "/settings/defaults?done=saved")
	require.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"Defaults saved.", `name="presets" value="2h0m0s" checked`, `<option value="2h0m0s" selected>2 hours</option>`,
		`name="lifetimes" value="2160h0m0s" checked`, "The configuration file caps this at 24 hours.",
		`<option value="168h0m0s" selected>7 days</option>`, `aria-current="page">Defaults<`,
		`id="field-handAll" name="handAll"`,
	} {
		assert.Contains(t, reply.Body, part)
	}

	assert.NotContains(t, reply.Body, `name="presets" value="15m0s" checked`)
	assert.NotContains(t, reply.Body, "Changed from the defaults")
}

// TestShowDefaultsFails covers defaults that cannot be read.
func TestShowDefaultsFails(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.defaults.EXPECT().Get(mock.Anything).Return(defaults.Defaults{}, errBroken)

	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/settings/defaults").Status)
}

// TestSaveDefaults covers saving the Defaults form. Every choice is read as
// a duration. A form the service refuses is explained, as is one that
// cannot be read. Any other failure is an error.
func TestSaveDefaults(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.defaults.EXPECT().Get(mock.Anything).Return(defaults.Builtin(ceiling), nil).Maybe()
	h.defaults.EXPECT().Choices().Return(defaults.ChoicesUnder(ceiling)).Maybe()
	h.defaults.EXPECT().Save(mock.Anything, "admin", defaults.Defaults{
		Overrides: defaults.Overrides{
			Presets: []time.Duration{4 * time.Hour, time.Hour}, Start: time.Hour, Longest: 12 * time.Hour,
			HandAll: 2 * time.Hour,
		},
		Tokens: defaults.Tokens{
			Lifetimes: []time.Duration{30 * 24 * time.Hour, 24 * time.Hour}, Start: 24 * time.Hour,
			Warning: 72 * time.Hour,
		},
		Changed: true,
	}).Return(nil).Once()
	h.defaults.EXPECT().Save(mock.Anything, "admin", mock.Anything).
		Return(fmt.Errorf("%w: offer at least one token lifetime", defaults.ErrInvalid)).Once()
	h.defaults.EXPECT().Save(mock.Anything, "admin", mock.Anything).Return(errBroken).Once()

	reply := h.page.Post(t, "/settings/defaults", defaultsForm())
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/defaults?done=saved", reply.Header.Get("Location"))

	reply = h.page.Post(t, "/settings/defaults", defaultsForm())
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. Offer at least one token lifetime.")

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/defaults", defaultsForm()).Status)

	garbled := defaultsForm()
	garbled.Set(fieldWarning, "soon")

	reply = h.page.Post(t, "/settings/defaults", garbled)
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "That form cannot be read.")
}

// TestResetDefaults covers resetting the defaults, and a reset that fails.
func TestResetDefaults(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.defaults.EXPECT().Reset(mock.Anything, "admin").Return(nil).Once()
	h.defaults.EXPECT().Reset(mock.Anything, "admin").Return(errBroken).Once()

	reply := h.page.Post(t, "/settings/defaults/reset", url.Values{})
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/defaults?done=reset", reply.Header.Get("Location"))

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/defaults/reset", url.Values{}).Status)
}
