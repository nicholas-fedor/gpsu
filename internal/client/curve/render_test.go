// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package curve

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// failing is a writer that always fails.
type failing struct{}

// Write fails.
//
// Returns:
//   - int: 0.
//   - error: always.
func (failing) Write([]byte) (int, error) {
	return 0, errors.New("closed")
}

// TestWriteCurve covers the curve a server runs. A line says which it is.
// It also says whether the curve is pinned and whether learning is enabled. Each
// point is a row.
func TestWriteCurve(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, WriteCurve(&out, "r730xd", &rest.CurveView{
		State: rest.CurveState{RevisionID: 3, Pinned: true, Learning: true}, Active: quiet,
	}))
	assert.Equal(t, "r730xd runs revision 3. It is pinned. Learning is enabled.\n\nTEMP   PERCENT\n45 °C  10%\n72 °C  50%\n",
		out.String())

	out.Reset()
	require.NoError(t, WriteCurve(&out, "r730xd", &rest.CurveView{Active: quiet}))
	assert.True(t, strings.HasPrefix(out.String(), "r730xd runs its template curve.\n"))
}

// TestWriteHistory covers a server's revisions. The one it runs is marked.
// It also covers a server without any.
func TestWriteHistory(t *testing.T) {
	t.Parallel()

	created := time.Date(2026, time.October, 22, 9, 0, 0, 0, time.Local)

	var out bytes.Buffer

	require.NoError(t, WriteHistory(&out, "r730xd", &rest.CurveView{
		State: rest.CurveState{RevisionID: 2},
		Revisions: []rest.CurveRevision{
			{Created: created, Author: "gpsu", Reason: "learned", ID: 3},
			{Created: created, Author: "nick", Reason: "quieter", ID: 2},
		},
	}))
	assert.Equal(t, "REVISION  CREATED              AUTHOR  REASON\n"+
		"3         2026-10-22 09:00:00  gpsu    learned\n"+
		"2 (runs)  2026-10-22 09:00:00  nick    quieter\n", out.String())

	out.Reset()
	require.NoError(t, WriteHistory(&out, "r730xd", &rest.CurveView{}))
	assert.Equal(t, "r730xd has no revisions. It runs its template curve.\n", out.String())
}

// TestWriteYAML covers exporting a curve. The import reads it back whole.
func TestWriteYAML(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, WriteYAML(&out, quiet))

	var read file

	require.NoError(t, util.DecodeYAML(out.Bytes(), &read))
	assert.Equal(t, quiet, read.Curve)

	require.Error(t, WriteYAML(failing{}, quiet))
}

// TestWriteChanges covers what each change says and a stream that fails.
func TestWriteChanges(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	require.NoError(t, WriteSaved(&out, "r730xd", &rest.CurveRevision{ID: 4}))
	require.NoError(t, WriteRolledBack(&out, "r730xd", 0))
	require.NoError(t, WriteRolledBack(&out, "r730xd", 3))
	require.NoError(t, WritePinned(&out, "r730xd"))
	require.NoError(t, WriteUnpinned(&out, "r730xd"))
	require.NoError(t, WriteLearning(&out, "r730xd"))
	require.NoError(t, WriteUnlearned(&out, "r730xd"))
	assert.Equal(t, "Saved revision 4. r730xd runs it.\n"+
		"r730xd runs its template curve again.\n"+
		"r730xd runs revision 3 again.\n"+
		"r730xd's curve is pinned. Learning can't change it.\n"+
		"r730xd's curve is unpinned.\n"+
		"Learning is enabled for r730xd. gpsu proposes revisions from its readings.\n"+
		"Learning is disabled for r730xd.\n", out.String())

	require.Error(t, WritePinned(failing{}, "r730xd"))
	require.Error(t, WriteCurve(failing{}, "r730xd", &rest.CurveView{}))
}
