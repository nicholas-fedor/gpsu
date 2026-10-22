// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package audit

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// TestExport covers downloading the filtered events. CSV has a header row
// and quotes as needed. JSON is an array of events with names. Neither pages,
// and an unknown format is refused.
func TestExport(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.events.EXPECT().QueryEvents(mock.Anything, mock.MatchedBy(func(query store.EventQuery) bool {
		return query.Limit == maxExport && query.Before == 0 && query.Action == "handoff"
	})).Return([]store.Event{{ID: 2, Actor: "nick", Action: "handoff", Detail: "inlet, 36 °C"}}, nil).Twice()

	reply := h.page.Get(t, "/audit/export?format=csv&action=handoff&before=9")
	require.Equal(t, http.StatusOK, reply.Status)
	assert.Equal(t, "text/csv; charset=utf-8", reply.Header.Get("Content-Type"))
	assert.Contains(t, reply.Header.Get("Content-Disposition"), "gpsu-audit.csv")
	assert.Contains(t, reply.Body, "id,time,actor,by,action,server,detail\n")
	assert.Contains(t, reply.Body, `2,`)
	assert.Contains(t, reply.Body, `,nick,Nick Fedor,handoff,,"inlet, 36 °C"`)

	reply = h.page.Get(t, "/audit/export?format=json&action=handoff")
	require.Equal(t, http.StatusOK, reply.Status)

	var rows []Exported
	require.NoError(t, json.Unmarshal([]byte(reply.Body), &rows))
	require.Len(t, rows, 1)
	assert.Equal(t, "Nick Fedor", rows[0].By)

	assert.Equal(t, http.StatusBadRequest, h.page.Get(t, "/audit/export?format=xml").Status)
}

// TestExportFailures covers an export whose events or names cannot be read.
func TestExportFailures(t *testing.T) {
	t.Parallel()

	h := newFixture(t, auth.RoleAdmin)
	h.events.EXPECT().QueryEvents(mock.Anything, mock.Anything).Return(nil, errors.New("gone")).Once()

	assert.Equal(t, http.StatusInternalServerError, h.page.Get(t, "/audit/export?format=csv").Status)
}
