// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/dashboards"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// starts are the dashboards everyone may start on.
var starts = append(dashboards.BuiltIns(), dashboards.Choice{ID: "d1", Name: "Fleet", BuiltIn: false})

// TestShowDashboards covers the Dashboards page. Hidden built-in dashboards
// have their switch off. The start page defaults to the last 24 hours. A
// shared dashboard is marked in the select.
func TestShowDashboards(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.dashboards.EXPECT().Site(mock.Anything).Return(dashboards.Site{Hidden: []string{"default-6h"}, Start: ""}, nil)
	h.dashboards.EXPECT().StartChoices(mock.Anything).Return(starts, nil)

	reply := h.page.Get(t, "/settings/dashboards?done=saved")
	assert.Equal(t, http.StatusOK, reply.Status)

	for _, part := range []string{
		"Dashboard settings saved.", `value="default-1h" checked`, `value="default-6h" aria-label`,
		`<option value="default" selected>Last 24 hours</option>`, `<option value="d1">Fleet · Shared</option>`,
	} {
		assert.Contains(t, reply.Body, part)
	}
}

// TestShowDashboardsFails covers choices that cannot be read and callers
// who may not manage them.
func TestShowDashboardsFails(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.dashboards.EXPECT().Site(mock.Anything).Return(dashboards.Site{}, errBroken).Once()
	h.dashboards.EXPECT().Site(mock.Anything).Return(dashboards.Site{}, nil).Once()
	h.dashboards.EXPECT().StartChoices(mock.Anything).Return(nil, errBroken).Once()

	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/settings/dashboards").Status)
	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/settings/dashboards").Status)

	operator := newFixture(t, auth.RoleOperator)
	assert.Equal(t, http.StatusForbidden, operator.page.Get(t, "/settings/dashboards").Status)
}

// TestSaveDashboards covers saving the choices. Built-in dashboards whose
// switch is off are hidden. The last 24 hours is stored as the default start
// page. A refusal is explained on the page and keeps what was sent.
func TestSaveDashboards(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.dashboards.EXPECT().SaveSite(mock.Anything, "admin",
		dashboards.Site{Hidden: []string{"default-6h", "default-7d"}, Start: ""}).Return(nil).Once()
	h.dashboards.EXPECT().SaveSite(mock.Anything, "admin", dashboards.Site{
		Hidden: []string{"default-1h", "default-6h", "default", "default-7d"}, Start: "d1",
	}).Return(refusal.Newf(dashboards.ErrInvalidSite, "enable at least one built-in dashboard")).Once()
	h.dashboards.EXPECT().SaveSite(mock.Anything, mock.Anything, mock.Anything).Return(errBroken).Once()
	h.dashboards.EXPECT().StartChoices(mock.Anything).Return(starts, nil)

	reply := h.page.Post(t, "/settings/dashboards", url.Values{
		"enabled": {"default-1h", "default"}, "start": {"default"},
	})
	assert.Equal(t, http.StatusSeeOther, reply.Status)
	assert.Equal(t, "/settings/dashboards?done=saved", reply.Header.Get("Location"))

	reply = h.page.Post(t, "/settings/dashboards", url.Values{"start": {"d1"}})
	assert.Equal(t, http.StatusBadRequest, reply.Status)
	assert.Contains(t, reply.Body, "Nothing was saved. Enable at least one built-in dashboard.")
	assert.Contains(t, reply.Body, `<option value="d1" selected>`)
	assert.NotContains(t, reply.Body, `checked aria-label="Enable`)

	assert.Equal(t, http.StatusInternalServerError, h.page.Post(t, "/settings/dashboards", url.Values{}).Status)
}
