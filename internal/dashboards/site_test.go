// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboards

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
)

// idsOf returns the IDs of dashboards in order.
//
// Parameters:
//   - list: the dashboards.
//
// Returns:
//   - []string: their IDs.
func idsOf(list []Dashboard) []string {
	ids := make([]string, 0, len(list))
	for _, dashboard := range list {
		ids = append(ids, dashboard.ID)
	}

	return ids
}

// TestSite covers the site choices. Hidden built-in dashboards leave every
// list. A role that may chart none of the enabled ones sees the ones it may
// chart. The choices are audited.
func TestSite(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	operator, viewer := fix.caller(t, auth.RoleOperator), fix.caller(t, auth.RoleViewer)

	site, err := fix.service.Site(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Site{Hidden: nil, Start: ""}, site)

	require.NoError(t, fix.service.SaveSite(t.Context(), "admin",
		Site{Hidden: []string{DefaultID + "-7d", DefaultID + "-1h", "fleet"}, Start: ""}))

	site, err = fix.service.Site(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Site{Hidden: []string{DefaultID + "-1h", DefaultID + "-7d"}, Start: ""}, site,
		"hidden ones keep tab order and unknown ones are dropped")

	list, err := fix.service.List(t.Context(), operator)
	require.NoError(t, err)
	assert.Equal(t, []string{DefaultID + "-6h", DefaultID}, idsOf(list))

	_, err = fix.service.Get(t.Context(), operator, DefaultID+"-1h")
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, fix.service.SaveSite(t.Context(), "admin",
		Site{Hidden: []string{DefaultID + "-1h", DefaultID + "-6h", DefaultID}, Start: DefaultID + "-7d"}))

	list, err = fix.service.List(t.Context(), viewer)
	require.NoError(t, err)
	assert.Equal(t, []string{DefaultID + "-1h", DefaultID + "-6h", DefaultID}, idsOf(list),
		"a viewer may not chart a week")

	events, err := fix.store.Events(t.Context(), 1)
	require.NoError(t, err)
	assert.Equal(t, "dashboards-site", events[0].Action)
	assert.Equal(t, "start default-7d · hidden default-1h default-6h default", events[0].Detail)

	require.NoError(t, fix.store.PutSetting(t.Context(), siteSetting, "{", time.Now(), "admin"))

	site, err = fix.service.Site(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Site{Hidden: nil, Start: ""}, site, "unreadable choices give the defaults")
}

// TestSaveSiteRefuses covers choices that cannot be saved. Every built-in
// dashboard hidden is refused. So is a start page that is hidden or not
// shared. A shared dashboard may be the start page.
func TestSaveSiteRefuses(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	admin := fix.caller(t, auth.RoleAdmin)

	private, err := fix.service.Create(t.Context(), admin, draft("Mine", false))
	require.NoError(t, err)

	shared, err := fix.service.Create(t.Context(), admin, draft("Fleet", true))
	require.NoError(t, err)

	all := []string{DefaultID + "-1h", DefaultID + "-6h", DefaultID, DefaultID + "-7d"}

	for _, site := range []Site{
		{Hidden: all, Start: ""},
		{Hidden: []string{DefaultID}, Start: ""},
		{Hidden: []string{DefaultID + "-7d"}, Start: DefaultID + "-7d"},
		{Hidden: nil, Start: private.ID},
		{Hidden: nil, Start: "missing"},
	} {
		require.ErrorIs(t, fix.service.SaveSite(t.Context(), "admin", site), ErrInvalidSite, "%+v", site)
	}

	require.NoError(t, fix.service.SaveSite(t.Context(), "admin", Site{Hidden: []string{DefaultID}, Start: shared.ID}))

	choices, err := fix.service.StartChoices(t.Context())
	require.NoError(t, err)
	assert.Equal(t, append(BuiltIns(), Choice{ID: shared.ID, Name: "Fleet", BuiltIn: false}), choices)
}

// TestCopyName covers naming a copy. A long name is cut to fit.
func TestCopyName(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Copy of Last 24 hours", CopyName("Last 24 hours"))
	assert.Equal(t, maxName, utf8.RuneCountInString(CopyName(strings.Repeat("é", maxName))))
}
