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
	"github.com/nicholas-fedor/gpsu/internal/charts"
)

// TestReadingsRoutes covers the series and readings. The query is read from
// the request. Each failure of the charts maps to its status. Bad queries are
// refused before they reach the charts.
func TestReadingsRoutes(t *testing.T) {
	t.Parallel()

	h := newHarness(t, auth.RoleViewer)
	from := time.Date(2026, time.October, 21, 0, 0, 0, 0, time.UTC)

	h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return([]charts.SeriesInfo{}, nil).Once()
	h.charts.EXPECT().Catalog(mock.Anything, "r730xd", mock.Anything).Return(nil, errBroken).Once()
	h.charts.EXPECT().Read(mock.Anything, mock.Anything, charts.Query{
		From: from, To: time.Time{}, IDs: []int64{1, 2}, Points: 50,
	}).Return(charts.Result{}, nil).Once()

	for _, err := range []error{
		fmt.Errorf("%w: no", charts.ErrInvalid), charts.ErrForbidden, charts.ErrNotFound, errBroken,
	} {
		h.charts.EXPECT().Read(mock.Anything, mock.Anything, mock.Anything).Return(charts.Result{}, err).Once()
	}

	code, _ := h.do(t, http.MethodGet, "/api/v1/servers/r730xd/series", "")
	assert.Equal(t, http.StatusOK, code)

	code, _ = h.do(t, http.MethodGet, "/api/v1/servers/r730xd/series", "")
	assert.Equal(t, http.StatusInternalServerError, code)

	code, _ = h.do(t, http.MethodGet, "/api/v1/readings?series=1,2&points=50&from=2026-10-21T00:00:00Z", "")
	assert.Equal(t, http.StatusOK, code)

	for _, want := range []int{
		http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError,
	} {
		code, _ = h.do(t, http.MethodGet, "/api/v1/readings?series=1", "")
		assert.Equal(t, want, code)
	}

	for _, target := range []string{
		"/api/v1/readings", "/api/v1/readings?series=x", "/api/v1/readings?series=1&points=x",
		"/api/v1/readings?series=1&from=x", "/api/v1/readings?series=1&to=x",
	} {
		code, _ = h.do(t, http.MethodGet, target, "")
		assert.Equal(t, http.StatusBadRequest, code, target)
	}

	code, _ = h.do(t, http.MethodGet, "/api/v1/servers/r720/series", "")
	assert.Equal(t, http.StatusNotFound, code)
}
