// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
)

// TestSetOverride covers setting an override. The request reaches the
// overrides with the caller. Each failure maps to its status, and a refusal
// says why. Bad requests and unknown servers are refused before they reach
// the overrides.
func TestSetOverride(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleOperator)
	actor := overrides.Actor{Access: h.caller.Access, Subject: "operator", Role: auth.RoleOperator}
	fixed := `{"kind":"fixed","percent":40,"duration":"30m"}`

	h.overrides.EXPECT().Set(mock.Anything, actor, "r730xd", overrides.Request{
		Kind: control.OverrideFixed, Duration: 30 * time.Minute, Percent: 40,
	}).Return(control.Override{Kind: control.OverrideFixed}, nil).Once()

	for _, err := range []error{
		fmt.Errorf("%w: too long", overrides.ErrInvalid), overrides.ErrForbidden, errBroken,
	} {
		h.overrides.EXPECT().Set(mock.Anything, actor, "r730xd", mock.Anything).Return(control.Override{}, err).Once()
	}

	for _, want := range []int{
		http.StatusOK, http.StatusBadRequest, http.StatusForbidden, http.StatusInternalServerError,
	} {
		code, body := h.do(t, http.MethodPut, "/api/v1/servers/r730xd/override", fixed)
		assert.Equal(t, want, code)

		if want == http.StatusBadRequest {
			assert.Equal(t, "too long", body)
		}
	}

	for body, want := range map[string]int{
		`{"kind":"fixed","percent":40,"duration":"x"}`: http.StatusBadRequest,
		`[]`: http.StatusBadRequest,
	} {
		code, _ := h.do(t, http.MethodPut, "/api/v1/servers/r730xd/override", body)
		assert.Equal(t, want, code, body)
	}

	code, _ := h.do(t, http.MethodPut, "/api/v1/servers/r720/override", fixed)
	assert.Equal(t, http.StatusNotFound, code)
}

// TestClearOverride covers ending an override. The caller reaches the
// overrides, and a failure is answered. An unknown server is refused, and so
// are roles below operator.
func TestClearOverride(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleOperator)
	actor := overrides.Actor{Access: h.caller.Access, Subject: "operator", Role: auth.RoleOperator}
	h.overrides.EXPECT().Clear(mock.Anything, actor, "r730xd").Return(nil).Once()
	h.overrides.EXPECT().Clear(mock.Anything, actor, "r730xd").Return(errBroken).Once()

	code, _ := h.do(t, http.MethodDelete, "/api/v1/servers/r730xd/override", "")
	assert.Equal(t, http.StatusNoContent, code)

	code, _ = h.do(t, http.MethodDelete, "/api/v1/servers/r730xd/override", "")
	assert.Equal(t, http.StatusInternalServerError, code)

	code, _ = h.do(t, http.MethodDelete, "/api/v1/servers/r720/override", "")
	assert.Equal(t, http.StatusNotFound, code)

	code, _ = newHarness(t, auth.RoleViewer).do(t, http.MethodDelete, "/api/v1/servers/r730xd/override", "")
	assert.Equal(t, http.StatusForbidden, code)
}
