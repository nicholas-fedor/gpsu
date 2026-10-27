// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/util"
)

// TestLearningSettings covers the learning settings. Left out, they take their
// defaults. Each value set within its bounds applies. A value out of bounds is
// refused. So is a window longer than the readings kept. So is a time of day
// that cannot be read.
func TestLearningSettings(t *testing.T) {
	t.Parallel()

	retention := 14 * 24 * time.Hour

	defaults, err := LearningSettings{}.Resolve(retention)
	require.NoError(t, err)
	assert.Equal(t, Learning{
		Target: 70, Margin: 3, Step: 2, Window: 7 * 24 * time.Hour, MinWindows: 3, At: util.TimeOfDay{Hour: 4, Minute: 0},
	}, defaults)

	set, err := LearningSettings{
		Target: new(65.0), Margin: new(5.0), Step: new(1.0), Window: new(48 * time.Hour), MinWindows: new(6),
		At: "02:30",
	}.Resolve(retention)
	require.NoError(t, err)
	assert.Equal(t, Learning{
		Target: 65, Margin: 5, Step: 1, Window: 48 * time.Hour, MinWindows: 6, At: util.TimeOfDay{Hour: 2, Minute: 30},
	}, set)

	short, err := LearningSettings{}.Resolve(3 * 24 * time.Hour)
	require.NoError(t, err)
	assert.Equal(t, 3*24*time.Hour, short.Window, "the default window never reaches past the readings kept")

	for name, bad := range map[string]LearningSettings{
		"cold target":   {Target: new(30.0)},
		"hot target":    {Target: new(99.0)},
		"margin":        {Margin: new(-1.0)},
		"step":          {Step: new(20.0)},
		"no windows":    {MinWindows: new(0)},
		"short window":  {Window: new(time.Minute)},
		"long window":   {Window: new(30 * 24 * time.Hour)},
		"unreadable at": {At: "dawn"},
	} {
		_, err = bad.Resolve(retention)
		require.ErrorIs(t, err, ErrInvalidSetting, name)
	}
}
