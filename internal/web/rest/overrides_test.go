// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/defaults"
	"github.com/nicholas-fedor/gpsu/internal/overrides"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// TestSetOverride covers setting an override. The request reaches the
// overrides with the caller. Each failure maps to its status. A refusal says
// why. Bad requests and unknown servers are refused before they reach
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
		refusal.Newf(overrides.ErrInvalid, "too long"), overrides.ErrForbidden, errBroken,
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
// overrides. A failure is answered. An unknown server is refused. So are
// roles below operator.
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

// TestOverrideChoices covers the override choices. Each duration is written
// as Go writes it. Choices that cannot be read are an error.
func TestOverrideChoices(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	h.defaults.EXPECT().Overrides(mock.Anything).Return(defaults.Builtin().Overrides, nil).Once()
	h.defaults.EXPECT().Overrides(mock.Anything).Return(defaults.Overrides{}, errBroken).Once()

	code, body := h.do(t, http.MethodGet, "/api/v1/overrides", "")
	require.Equal(t, http.StatusOK, code, body)
	assert.JSONEq(t, `{"start":"2h0m0s","longest":"24h0m0s","handAll":"1h0m0s",`+
		`"presets":["30m0s","1h0m0s","2h0m0s","4h0m0s","8h0m0s","24h0m0s"]}`, body)

	code, _ = h.do(t, http.MethodGet, "/api/v1/overrides", "")
	assert.Equal(t, http.StatusInternalServerError, code)
}

// TestHandAll covers handing every server to the iDRAC over the API. The
// request reaches the overrides with the caller and every server. Each
// failure maps to its status.
func TestHandAll(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleOperator)
	actor := overrides.Actor{Access: h.caller.Access, Subject: "operator", Role: auth.RoleOperator}

	h.overrides.EXPECT().HandAll(mock.Anything, actor, []string{"r730xd"}).Return(nil).Once()
	h.overrides.EXPECT().HandAll(mock.Anything, actor, mock.Anything).Return(overrides.ErrForbidden).Once()
	h.overrides.EXPECT().HandAll(mock.Anything, actor, mock.Anything).Return(errBroken).Once()

	for _, want := range []int{http.StatusNoContent, http.StatusForbidden, http.StatusInternalServerError} {
		code, _ := h.do(t, http.MethodPost, "/api/v1/servers/hand-all", "")
		assert.Equal(t, want, code)
	}
}
