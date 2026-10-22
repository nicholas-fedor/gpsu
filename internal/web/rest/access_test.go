// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
)

// TestAccessRoutes covers the access settings. An admin reads and saves
// them. An admin also resets them. Invalid settings and failures are answered. Other roles are
// refused.
func TestAccessRoutes(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleAdmin)
	h.access.EXPECT().Table(mock.Anything).Return(access.Table{}, nil).Times(3)
	h.access.EXPECT().Save(mock.Anything, "admin", mock.Anything).Return(nil).Once()
	h.access.EXPECT().Save(mock.Anything, "admin", mock.Anything).
		Return(fmt.Errorf("%w: no", access.ErrInvalid)).Once()
	h.access.EXPECT().Reset(mock.Anything, "admin").Return(nil).Once()

	code, _ := h.do(t, http.MethodGet, "/api/v1/access", "")
	assert.Equal(t, http.StatusOK, code)

	code, _ = h.do(t, http.MethodPut, "/api/v1/access", `{}`)
	assert.Equal(t, http.StatusOK, code)

	code, _ = h.do(t, http.MethodPut, "/api/v1/access", `{}`)
	assert.Equal(t, http.StatusBadRequest, code)

	code, _ = h.do(t, http.MethodPut, "/api/v1/access", `{"roles":[]}`)
	assert.Equal(t, http.StatusBadRequest, code)

	code, _ = h.do(t, http.MethodDelete, "/api/v1/access", "")
	assert.Equal(t, http.StatusOK, code)

	failing := newHarness(t, auth.RoleAdmin)
	failing.access.EXPECT().Table(mock.Anything).Return(access.Table{}, errBroken).Once()
	failing.access.EXPECT().Save(mock.Anything, "admin", mock.Anything).Return(errBroken).Once()
	failing.access.EXPECT().Reset(mock.Anything, "admin").Return(errBroken).Once()

	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		code, _ = failing.do(t, method, "/api/v1/access", `{}`)
		assert.Equal(t, http.StatusInternalServerError, code, method)
	}

	code, _ = newHarness(t, auth.RoleOperator).do(t, http.MethodGet, "/api/v1/access", "")
	assert.Equal(t, http.StatusForbidden, code)
}
