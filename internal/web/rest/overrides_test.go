// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
)

// TestSetOverride covers setting an override: a fixed speed for operators,
// a hand-off for roles that may, and bad requests, unknown servers, refused
// overrides, and failed writes answered.
func TestSetOverride(t *testing.T) {
	t.Parallel()

	fixed := `{"kind":"fixed","percent":40,"duration":"30m"}`
	handOff := `{"kind":"auto","percent":0,"duration":"1h"}`

	operator := newHarness(t, auth.RoleOperator)
	operator.overrides.EXPECT().Set(mock.Anything, "r730xd", mock.Anything).Return(nil).Twice()
	operator.history.EXPECT().Audit(mock.Anything, mock.Anything).Return(nil).Twice()

	for _, body := range []string{fixed, handOff} {
		code, _ := operator.do(t, http.MethodPut, "/api/v1/servers/r730xd/override", body)
		assert.Equal(t, http.StatusOK, code, body)
	}

	viewer := newHarness(t, auth.RoleViewer)

	for _, body := range []string{fixed, handOff} {
		code, _ := viewer.do(t, http.MethodPut, "/api/v1/servers/r730xd/override", body)
		assert.Equal(t, http.StatusForbidden, code, body)
	}

	viewer.caller.Access.Grants[access.HandToIDRAC] = true
	viewer.overrides.EXPECT().Set(mock.Anything, "r730xd", mock.Anything).Return(nil).Once()
	viewer.history.EXPECT().Audit(mock.Anything, mock.Anything).Return(nil).Once()

	code, _ := viewer.do(t, http.MethodPut, "/api/v1/servers/r730xd/override", handOff)
	assert.Equal(t, http.StatusOK, code)

	failing := newHarness(t, auth.RoleOperator)
	failing.overrides.EXPECT().Set(mock.Anything, "r730xd", mock.Anything).Return(control.ErrOverride).Once()
	failing.overrides.EXPECT().Set(mock.Anything, "r730xd", mock.Anything).Return(errBroken).Once()

	for body, want := range map[string]int{
		`{"kind":"fixed","percent":40,"duration":"25h"}`: http.StatusBadRequest,
		`{"kind":"fixed","percent":40,"duration":"x"}`:   http.StatusBadRequest,
		`[]`: http.StatusBadRequest,
	} {
		code, _ = failing.do(t, http.MethodPut, "/api/v1/servers/r730xd/override", body)
		assert.Equal(t, want, code, body)
	}

	code, _ = failing.do(t, http.MethodPut, "/api/v1/servers/r730xd/override", fixed)
	assert.Equal(t, http.StatusBadRequest, code, "the controller refused the override")

	code, _ = failing.do(t, http.MethodPut, "/api/v1/servers/r730xd/override", fixed)
	assert.Equal(t, http.StatusInternalServerError, code)

	code, _ = failing.do(t, http.MethodPut, "/api/v1/servers/r720/override", fixed)
	assert.Equal(t, http.StatusNotFound, code)
}

// TestClearOverride covers ending an override: operators only, an unknown
// server refused, and a failed write answered.
func TestClearOverride(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleOperator)
	h.overrides.EXPECT().Clear(mock.Anything, "r730xd").Return(errBroken).Once()

	code, _ := h.do(t, http.MethodDelete, "/api/v1/servers/r730xd/override", "")
	assert.Equal(t, http.StatusInternalServerError, code)

	code, _ = h.do(t, http.MethodDelete, "/api/v1/servers/r720/override", "")
	assert.Equal(t, http.StatusNotFound, code)

	code, _ = newHarness(t, auth.RoleViewer).do(t, http.MethodDelete, "/api/v1/servers/r730xd/override", "")
	assert.Equal(t, http.StatusForbidden, code)
}
